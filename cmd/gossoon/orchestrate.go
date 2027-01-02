package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/controller"
	"github.com/groovy-sky/gossoon/internal/evidence"
	"github.com/groovy-sky/gossoon/internal/goquality"
	"github.com/groovy-sky/gossoon/internal/inference"
	"github.com/groovy-sky/gossoon/internal/mcpserver"
	"github.com/groovy-sky/gossoon/internal/verification"
)

func runPlan(args []string) error {
	flags := flag.NewFlagSet("plan", flag.ContinueOnError)
	root := flags.String("root", ".", "trusted repository root")
	endpoint := flags.String("endpoint", "http://127.0.0.1:8080", "model endpoint")
	taskPath := flags.String("task", "", "authoritative task JSON")
	workspaceDir := flags.String("workspace-dir", "", "writable copy of repository workspace/")
	outputDir := flags.String("artifacts", "artifacts", "artifact output directory")
	runGUID := flags.String("run-guid", "", "optional per-run GUID subfolder under artifacts/runs/<guid> for intermediate results")
	jobGUID := flags.String("job-guid", "", "optional per-issue GUID; included in generated step test filenames to keep them unique")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	ctx, cancel, err := orchestrationContext(assets.Limits)
	if err != nil {
		return err
	}
	defer cancel()
	task, taskData, err := loadTask(*taskPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outputDir, 0o755); err != nil {
		return err
	}
	middleDir, err := resolveMiddleArtifactDir(*outputDir, *runGUID, "plan", task.TaskID)
	if err != nil {
		return err
	}
	draftPrompt, err := os.ReadFile(filepath.Join(*root, "prompts", "planner.txt"))
	if err != nil {
		return err
	}
	scaffoldPrompt, err := os.ReadFile(filepath.Join(*root, "prompts", "planner-scaffold.txt"))
	if err != nil {
		return err
	}
	testPrompt, err := os.ReadFile(filepath.Join(*root, "prompts", "planner-test.txt"))
	if err != nil {
		return err
	}
	draftSchema, err := os.ReadFile(filepath.Join(*root, "schemas", "plan-draft.schema.json"))
	if err != nil {
		return err
	}
	scaffoldSchema, err := os.ReadFile(filepath.Join(*root, "schemas", "scaffold.schema.json"))
	if err != nil {
		return err
	}
	testSpecSchema, err := os.ReadFile(filepath.Join(*root, "schemas", "step-test-spec.schema.json"))
	if err != nil {
		return err
	}
	client := newInferenceClient(assets, *endpoint)
	var usage inference.TokenUsage
	client.OnUsage = usage.Add
	client.OnExchange = exchangeRecorder(middleDir)
	defer writeTokenUsageSummary(middleDir, "plan", &usage)
	profile := assets.Profiles["planner"]
	taskText := inference.SanitizePromptInput("contract", taskData, &task)

	var draft contracts.Draft
	draftConversation, err := startToolConversation(
		ctx, &client, profile, string(draftPrompt), taskText, *workspaceDir,
		[]string{"ls", "find", "cat", "grep"}, assets.Limits)
	if err != nil {
		return fmt.Errorf("inspect workspace for draft: %w", err)
	}
	draftAttempts := min(max(1, assets.Limits.MaxContractRevisions), 3)
	var lastDraftRaw []byte
	var lastDraftErr error
	for attempt := 1; attempt <= draftAttempts; attempt++ {
		var messages []inference.Message
		if attempt == 1 {
			messages = withFinalInstruction(draftConversation,
				"Return only the schema-valid draft JSON. Do not emit source code, tests, step numbers, or check IDs; every requirement ID (R1..Rn) must appear in at least one step's requirement_ids.")
		} else {
			messages = []inference.Message{
				{Role: "system", Content: string(draftPrompt)},
				{Role: "user", Content: buildDraftRepairPrompt(taskText, task, lastDraftRaw, lastDraftErr)},
			}
		}
		attemptProfile := retryProfile(profile, attempt)
		result, completeErr := client.CompleteStructuredMessages(
			ctx, attemptProfile, messages, draftSchema, &draft)
		if completeErr == nil {
			draft.Normalize()
			completeErr = draft.Validate(task, assets.Limits.MaxPlanSteps)
		}
		if err := writeAttemptArtifact(middleDir, "draft", attempt, result.Raw, completeErr); err != nil {
			return err
		}
		if completeErr == nil {
			break
		}
		if attempt == draftAttempts {
			return fmt.Errorf("draft failed validation after %d attempts: %w", attempt, completeErr)
		}
		lastDraftRaw = result.Raw
		lastDraftErr = completeErr
	}
	if err := writeJSONFile(filepath.Join(*outputDir, "draft.json"), draft); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "gossoon: draft validated (%d step(s))\n", len(draft.Steps))

	draftData, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	draftText := inference.SanitizePromptInput("", draftData, nil)

	// Phase 1: Generate and compile-check a minimal Go API scaffold.
	scaffoldBaseDir, err := os.MkdirTemp("", "gossoon-scaffold-*")
	if err != nil {
		return fmt.Errorf("create scaffold temp dir: %w", err)
	}
	defer os.RemoveAll(scaffoldBaseDir)

	var activeScaffoldDir string
	var scaffold contracts.Scaffold
	var lastScaffoldRaw []byte
	var lastScaffoldErr error
	for attempt := 1; attempt <= assets.Limits.MaxAttemptsPerStep; attempt++ {
		attemptProfile := retryProfile(profile, attempt)
		retryRaw := lastScaffoldRaw
		if attempt == assets.Limits.MaxAttemptsPerStep && attempt > 1 {
			retryRaw = nil
		}
		scaffoldUserPrompt := buildScaffoldPrompt(taskText, draftText, retryRaw, lastScaffoldErr)
		scaffoldMessages := []inference.Message{
			{Role: "system", Content: string(scaffoldPrompt)},
			{Role: "user", Content: scaffoldUserPrompt},
		}
		attemptDir := filepath.Join(scaffoldBaseDir, fmt.Sprintf("attempt-%02d", attempt))
		if err := os.MkdirAll(attemptDir, 0o755); err != nil {
			return fmt.Errorf("create scaffold attempt dir: %w", err)
		}
		scaffold = contracts.Scaffold{}
		scaffoldResult, completeErr := client.CompleteStructuredMessages(
			ctx, attemptProfile, scaffoldMessages, scaffoldSchema, &scaffold)
		if completeErr == nil {
			completeErr = contracts.MaterializeAndValidateScaffold(ctx, &scaffold, draft, attemptDir)
		}
		if err := writeAttemptArtifact(middleDir, "scaffold", attempt, scaffoldResult.Raw, completeErr); err != nil {
			return err
		}
		if completeErr == nil {
			activeScaffoldDir = attemptDir
			if err := writeJSONFile(filepath.Join(*outputDir, "scaffold.json"), scaffold); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "gossoon: phase 1 scaffold validated (%d file(s))\n", len(scaffold.Files))
			break
		}
		if ctx.Err() != nil {
			return fmt.Errorf("scaffold session: %w", completeErr)
		}
		// The scaffold only guides later phases, so planning can go on without it.
		// An answer that ran on would cost as much again, so it is not retried.
		ranOn := errors.Is(completeErr, context.DeadlineExceeded) || errors.Is(completeErr, inference.ErrCompletionTruncated)
		if ranOn || attempt == assets.Limits.MaxAttemptsPerStep {
			fmt.Fprintf(os.Stderr, "gossoon: continuing without a scaffold after attempt %d/%d: %v\n",
				attempt, assets.Limits.MaxAttemptsPerStep, completeErr)
			scaffold = contracts.Scaffold{SchemaVersion: 1}
			break
		}
		fmt.Fprintf(os.Stderr, "gossoon: phase 1 scaffold attempt %d/%d failed: %v\n",
			attempt, assets.Limits.MaxAttemptsPerStep, completeErr)
		lastScaffoldErr = completeErr
		lastScaffoldRaw = scaffoldResult.Raw
	}

	// Phase 2: Generate and compile-check frozen acceptance tests per step.
	results := make([]contracts.StepTestResult, len(draft.Steps))
	usedPaths := map[string]bool{}
	pkgTestHistory := map[string][]string{}
	for i, step := range draft.Steps {
		stepNumber := i + 1
		if err := ensureWorkspaceDir(*workspaceDir, step.EditablePath); err != nil {
			return fmt.Errorf("prepare step %d directory %q: %w", stepNumber, step.EditablePath, err)
		}
		testFileName, err := stepTestFileName(stepNumber, task.TaskID, *jobGUID)
		if err != nil {
			return err
		}
		targetRepoPath := step.EditablePath + "/" + testFileName
		targetToolPath := stripWorkspacePrefix(targetRepoPath)
		pkgRelDir := stripWorkspacePrefix(step.EditablePath)
		pkgName := inferGoPackageName(step.EditablePath)
		assignment := fmt.Sprintf("%s\n\n## Approved Draft\n%s\n\n## Assigned Step\nnumber: %d\nsummary: %s\neditable_path: %s\ntarget_test_file: %s\npackage_name: %s\nrequirements: %s",
			taskText, draftText, stepNumber, step.Summary, step.EditablePath, targetToolPath, pkgName,
			strings.Join(step.RequirementIDs, ", "))
		hasScaffoldPkg := false
		if activeScaffoldDir != "" {
			scaffoldPkgDir := filepath.Join(activeScaffoldDir, filepath.FromSlash(pkgRelDir))
			if api, apiErr := contracts.ExtractPackageAPI(scaffoldPkgDir); apiErr == nil && api.PackageName != "" {
				hasScaffoldPkg = true
				if summary := api.FormatSummary(); summary != "" {
					assignment += "\n\n## Compiled Package API (Phase 1 Scaffold — use these exact types and signatures)\n```go\n" + summary + "\n```"
				}
				if skeleton, skErr := contracts.GenerateTestSkeleton(api); skErr == nil && len(api.Funcs) > 0 {
					assignment += "\n\n## AST-Generated Test Skeleton (reference signatures)\n```go\n" + strings.TrimSpace(skeleton) + "\n```"
				}
			}
		}
		if prior := formatPriorPackageTests(pkgTestHistory[step.EditablePath]); prior != "" {
			assignment += "\n\n## Prior Frozen Tests in Same Package (reuse these exact type/function names)\n" + prior
		}
		var lastErr error
		var lastRawSpec []byte
		var lastRendered string
		for attempt := 1; attempt <= assets.Limits.MaxAttemptsPerStep; attempt++ {
			attemptProfile := retryProfile(profile, attempt)
			retryRaw := lastRawSpec
			retryRendered := lastRendered
			if attempt == assets.Limits.MaxAttemptsPerStep && attempt > 1 {
				retryRaw = nil
				retryRendered = ""
			}
			userPrompt := buildPlannerTestSpecPrompt(assignment, retryRaw, retryRendered, lastErr)
			conversation := []inference.Message{
				{Role: "system", Content: string(testPrompt)},
				{Role: "user", Content: userPrompt},
			}
			var spec contracts.StepTestSpec
			specResult, completeErr := client.CompleteStructuredMessages(
				ctx, attemptProfile, conversation, testSpecSchema, &spec)
			var rendered string
			if completeErr == nil {
				contracts.SuffixTestNames(&spec, stepNumber)
				contracts.PruneOtherStepPaths(&spec, draft, step.EditablePath)
				contracts.PruneGuessedGoChecks(&spec, scaffold, step.EditablePath)
				rendered, completeErr = contracts.RenderStepTest(spec, targetRepoPath, pkgName)
			}
			var stepResult contracts.StepTestResult
			if completeErr == nil {
				fullPath := filepath.Join(*workspaceDir, filepath.FromSlash(targetToolPath))
				if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
					return fmt.Errorf("create step %d test dir: %w", stepNumber, err)
				}
				if err := os.WriteFile(fullPath, []byte(rendered), 0o600); err != nil {
					return fmt.Errorf("write step %d test %s: %w", stepNumber, targetRepoPath, err)
				}
				if hasScaffoldPkg {
					if compileErr := contracts.CompileCheckWorkspace(ctx, activeScaffoldDir, *workspaceDir, pkgRelDir, true); compileErr != nil {
						_ = os.Remove(fullPath)
						completeErr = fmt.Errorf("rendered Go test failed go test -c against scaffold: %w", compileErr)
					}
				}
				if completeErr == nil {
					stepResult = contracts.StepTestResult{
						Status:  "ready",
						Summary: strings.TrimSpace(spec.Summary),
						Path:    targetRepoPath,
					}
				}
			}
			artifactPayload := map[string]any{"result": stepResult, "spec_raw": string(specResult.Raw)}
			if rendered != "" {
				artifactPayload["file_content"] = rendered
			}
			rawResult, _ := json.Marshal(artifactPayload)
			if err := writeAttemptArtifact(middleDir, fmt.Sprintf("step-%02d-test", stepNumber), attempt, rawResult, completeErr); err != nil {
				return err
			}
			if completeErr == nil {
				results[i] = stepResult
				fmt.Fprintf(os.Stderr, "gossoon: step %d/%d test accepted (%s)\n", stepNumber, len(draft.Steps), results[i].Path)
				usedPaths[results[i].Path] = true
				pkgTestHistory[step.EditablePath] = append(pkgTestHistory[step.EditablePath], rendered)
				relative := strings.TrimPrefix(results[i].Path, "workspace/")
				if err := os.Chmod(filepath.Join(*workspaceDir, filepath.FromSlash(relative)), 0o444); err != nil {
					return fmt.Errorf("freeze step %d test: %w", stepNumber, err)
				}
				break
			}
			if ctx.Err() != nil {
				return fmt.Errorf("test session for step %d: %w", stepNumber, completeErr)
			}
			if attempt == assets.Limits.MaxAttemptsPerStep {
				return fmt.Errorf("step %d test failed after %d attempts: %w",
					stepNumber, attempt, completeErr)
			}
			fmt.Fprintf(os.Stderr, "gossoon: step %d/%d test attempt %d/%d failed: %v\n",
				stepNumber, len(draft.Steps), attempt, assets.Limits.MaxAttemptsPerStep, completeErr)
			lastErr = completeErr
			lastRawSpec = specResult.Raw
			lastRendered = rendered
		}
	}
	contract, err := contracts.BuildContract(task, draft, results, *workspaceDir, verification.IDs())
	if err != nil {
		return err
	}
	if len(scaffold.Files) > 0 {
		contract.ScaffoldFiles = append([]contracts.ScaffoldFile(nil), scaffold.Files...)
	}
	knownChecks := make(map[string]struct{})
	for _, id := range verification.IDs() {
		knownChecks[id] = struct{}{}
	}
	if err := contract.Validate(task, knownChecks); err != nil {
		return err
	}
	if err := writeJSONFile(filepath.Join(*outputDir, "contract.json"), contract); err != nil {
		return err
	}
	return writeJSONFile(filepath.Join(*outputDir, "proposal.json"), contracts.DoerResult{
		Status: "blocked", Summary: "baseline planning artifact; no implementation proposal", Edits: []contracts.Edit{}, CheckIDs: []string{},
	})
}

func runWork(args []string) error {
	flags := flag.NewFlagSet("work", flag.ContinueOnError)
	root := flags.String("root", ".", "trusted repository root")
	endpoint := flags.String("endpoint", "http://127.0.0.1:8080", "model endpoint")
	taskPath := flags.String("task", "", "authoritative task JSON")
	contractPath := flags.String("contract", "", "approved contract JSON")
	candidateRoot := flags.String("candidate-root", "", "writable candidate repository copy")
	baseRoot := flags.String("base-root", "", "unmodified candidate repository copy")
	baseRevision := flags.String("base-revision", "", "candidate base revision")
	verifierImage := flags.String("verifier-image", "", "GHCR verifier image")
	outputDir := flags.String("artifacts", "artifacts", "artifact output directory")
	runGUID := flags.String("run-guid", "", "optional per-run GUID subfolder under artifacts/runs/<guid> for intermediate results")
	stepFlag := flags.Int("step", 0, "optional 1-based contract step to implement (0 runs all steps)")
	proposalPath := flags.String("out", "artifacts/proposal.json", "proposal output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *verifierImage == "" {
		return fmt.Errorf("verifier-image is required for networkless feedback")
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	ctx, cancel, err := orchestrationContext(assets.Limits)
	if err != nil {
		return err
	}
	defer cancel()
	task, taskData, err := loadTask(*taskPath)
	if err != nil {
		return err
	}
	_, contract, err := controller.ValidateContract(*taskPath, *contractPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*outputDir, 0o755); err != nil {
		return err
	}
	middleDir, err := resolveMiddleArtifactDir(*outputDir, *runGUID, "work", task.TaskID)
	if err != nil {
		return err
	}
	prompt, err := os.ReadFile(filepath.Join(*root, "prompts", "doer.txt"))
	if err != nil {
		return err
	}
	goCacheDir, err := os.MkdirTemp("", "gossoon-gocache-*")
	if err != nil {
		return fmt.Errorf("create go cache dir: %w", err)
	}
	defer os.RemoveAll(goCacheDir)
	client := newInferenceClient(assets, *endpoint)
	var usage inference.TokenUsage
	client.OnUsage = usage.Add
	client.OnExchange = exchangeRecorder(middleDir)
	defer writeTokenUsageSummary(middleDir, "work", &usage)
	profile := assets.Profiles["executor"]
	taskText := inference.SanitizePromptInput("contract", taskData, &task)
	doerInput, err := marshalDoerInput(task, contract)
	if err != nil {
		return err
	}
	contractText := inference.SanitizePromptInput("doer-result", doerInput, nil)
	frozen := make(map[string]string, len(contract.TestFiles))
	frozenToolPaths := make(map[string]bool, len(contract.TestFiles))
	for _, test := range contract.TestFiles {
		frozen[test.Path] = test.Content
		frozenToolPaths[stripWorkspacePrefix(test.Path)] = true
	}
	if *stepFlag < 0 || *stepFlag > len(contract.Steps) {
		return fmt.Errorf("invalid step %d for contract with %d steps", *stepFlag, len(contract.Steps))
	}
	startIdx, endIdx := 0, len(contract.Steps)
	if *stepFlag > 0 {
		startIdx = *stepFlag - 1
		endIdx = *stepFlag
	}
	for i := startIdx; i < endIdx; i++ {
		step := contract.Steps[i]
		stepNumber := i + 1
		if err := unlockAcceptanceFiles(*candidateRoot, contract); err != nil {
			return err
		}
		if err := controller.MaterializeAcceptance(*contractPath, *candidateRoot, stepNumber); err != nil {
			return err
		}
		if err := freezeAcceptanceFiles(*candidateRoot, contract); err != nil {
			return err
		}
		if err := writeStepTestArtifacts(middleDir, stepNumber, contract.TestFiles); err != nil {
			return err
		}
		allowedWriteDirs := make([]string, 0, len(step.EditablePaths))
		for _, editable := range step.EditablePaths {
			if err := ensureWorkspaceDir(filepath.Join(*candidateRoot, "workspace"), editable); err != nil {
				return fmt.Errorf("prepare step %d directory %q: %w", stepNumber, editable, err)
			}
			allowedWriteDirs = append(allowedWriteDirs, stripWorkspacePrefix(editable))
		}
		stepScope := mcpToolScope{
			allowedWriteDirs: allowedWriteDirs,
			frozenPaths:      frozenToolPaths,
			autoOverwrite:    true,
			candidateRoot:    *candidateRoot,
			verifierImage:    *verifierImage,
			goCacheDir:       goCacheDir,
			checkTimeout:     time.Duration(assets.Limits.CheckTimeoutSeconds) * time.Second,
		}
		// Read before stubs and starter files are added: these are earlier steps' work.
		stepScope.earlierFiles, err = readEarlierGoFiles(*candidateRoot, step.EditablePaths, frozen)
		if err != nil {
			return fmt.Errorf("read step %d existing files: %w", stepNumber, err)
		}
		// The first step is normally only folders and docs, which needs no model.
		layoutDone := false
		if stepNumber == 1 {
			layoutDone, err = materializeLayout(*candidateRoot, stepNumber, step.Summary, contract.TestFiles)
			if err != nil {
				return fmt.Errorf("materialize step %d layout: %w", stepNumber, err)
			}
		}
		materializedStubs, err := materializeStepScaffold(*candidateRoot, contract.ScaffoldFiles, step, contract.Steps, frozen)
		if err != nil {
			return fmt.Errorf("materialize step %d scaffold: %w", stepNumber, err)
		}
		requireUnitTests := stepRequiresUnitTests(stepNumber, contract.TestFiles)
		requireStubEdits := requireUnitTests || stepHasBehavioralUnitTests(stepNumber, contract.TestFiles)
		var plannedImplStubs, plannedTestFiles []string
		if !layoutDone {
			plannedImplStubs, plannedTestFiles, err = materializePlannedFiles(*candidateRoot, stepForPlannedMaterialization(step, requireUnitTests), frozen)
			if err != nil {
				return fmt.Errorf("materialize step %d planned files: %w", stepNumber, err)
			}
			materializedStubs = append(materializedStubs, plannedImplStubs...)
			sort.Strings(materializedStubs)
		}
		stepScope.stubFiles = make(map[string]string, len(materializedStubs))
		for _, stub := range materializedStubs {
			data, err := os.ReadFile(filepath.Join(*candidateRoot, filepath.FromSlash(stub)))
			if err != nil {
				return fmt.Errorf("read step %d stub %s: %w", stepNumber, stub, err)
			}
			stepScope.stubFiles[stripWorkspacePrefix(stub)] = string(data)
		}
		starterTestFiles, err := materializeStarterUnitTestFiles(*candidateRoot, step, stepNumber, contract.TestFiles, frozen)
		if err != nil {
			return fmt.Errorf("materialize step %d starter unit test: %w", stepNumber, err)
		}
		starterTestFiles = append(starterTestFiles, plannedTestFiles...)
		sort.Strings(starterTestFiles)
		stepWorkspaceBefore, err := snapshotWorkspace(filepath.Join(*candidateRoot, "workspace"))
		if err != nil {
			return err
		}
		buildAssignment := func(files []string) string {
			text := fmt.Sprintf("%s\n\n## Approved Contract\n%s\n\n## Assignment\nstep: %d of %d\nsummary: %s\neditable_paths: %s\nfile_paths_must_start_with: %s\nchecks: %s\nworkspace_files: %s",
				taskText, contractText, stepNumber, len(contract.Steps), step.Summary,
				strings.Join(step.EditablePaths, ", "), strings.Join(allowedWriteDirs, ", "),
				strings.Join(step.CheckIDs, ", "), strings.Join(files, ", "))
			if len(materializedStubs) > 0 {
				toolStubs := make([]string, len(materializedStubs))
				for idx, p := range materializedStubs {
					toolStubs[idx] = stripWorkspacePrefix(p)
				}
				instruction := "These stub files already exist for later steps. Leave them unchanged unless a frozen test below needs a change, and do not redeclare their symbols in another file: "
				if requireStubEdits {
					instruction = "Send the complete new content of these pre-populated stub files instead of creating duplicate files: "
				}
				text += "\n\n## Starter Scaffold Stubs For This Step\n" + instruction + strings.Join(toolStubs, ", ")
			}
			if len(starterTestFiles) > 0 {
				toolTests := make([]string, len(starterTestFiles))
				for idx, p := range starterTestFiles {
					toolTests[idx] = stripWorkspacePrefix(p)
				}
				text += "\n\n## Starter Unit Test File For This Step\nPut your unit tests in this file (never in a frozen `step_*_test.go` file): " + strings.Join(toolTests, ", ")
				text += fmt.Sprintf("\nEach Test* function must call real package functions and contain real assertions (t.Error, t.Errorf, t.Fatal, t.Fatalf, t.Fail, t.FailNow, or t.Run), achieving at least %.0f%% statement coverage; never leave comment-only or tautological test stubs.", minStepCoveragePercent)
				for _, dir := range allowedWriteDirs {
					if strings.Contains(dir, "/cmd/") || strings.HasPrefix(dir, "cmd/") {
						text += " Keep CLI flag parsing and I/O logic in a testable run(args, in, out, errOut) helper called from main()."
						break
					}
				}
			}
			if stepTests := formatStepAcceptanceTests(stepNumber, contract.TestFiles); stepTests != "" {
				text += "\n\n## Frozen Acceptance Tests For This Step (read-only: never send these files)\n" + stepTests
			}
			return text
		}
		// generate asks for the step's files. The fixed part of the request comes
		// first so that the model server can reuse it between attempts.
		generate := func(attemptProfile config.Profile, failure string) (string, error) {
			files, err := listWorkspaceFiles(filepath.Join(*candidateRoot, "workspace"))
			if err != nil {
				return "", err
			}
			current, err := fileContext(*candidateRoot, allowedWriteDirs, frozenToolPaths)
			if err != nil {
				return "", err
			}
			request := buildAssignment(files) + current
			if failure != "" {
				hint := "Fix the cause of this failure. Send only the files you change."
				if strings.Contains(failure, "--- FAIL:") && !strings.Contains(failure, "[build failed]") {
					hint += " Do not rewrite non-test files that already compile and pass unless the failure requires changing them."
				}
				request += "\n\n## The Previous Attempt Failed\n" + hint + "\n" + failure
			}
			return saveFiles(ctx, &client, attemptProfile, string(prompt), request,
				filepath.Join(*candidateRoot, "workspace"), stepScope)
		}
		// A completed layout goes straight to verification; the model runs only if that fails.
		var notSaved string
		if !layoutDone {
			notSaved, err = generate(profile, "")
			if err != nil {
				return fmt.Errorf("start work session for step %d: %w", stepNumber, err)
			}
		}
		if err := validateStepWorkspaceChanges(
			filepath.Join(*candidateRoot, "workspace"), stepWorkspaceBefore, step, frozen); err != nil {
			return fmt.Errorf("step %d violated its edit boundary: %w", stepNumber, err)
		}
		stepPassed := false
		var previousFeedback string
		var previousSnapshot map[string]string
		usedFreshRecovery := false
		for attempt := 1; attempt <= assets.Limits.MaxAttemptsPerStep; attempt++ {
			workSummary, _ := json.Marshal(contracts.WorkResult{
				Status:  "ready_for_verification",
				Summary: fmt.Sprintf("step %d attempt %d files saved", stepNumber, attempt),
			})
			if err := writeAttemptArtifact(middleDir, fmt.Sprintf("step-%02d-work", stepNumber), attempt, workSummary, nil); err != nil {
				return err
			}
			if editsSnapshot, diffErr := synthesizeWorkspaceEdits(
				filepath.Join(*baseRoot, "workspace"),
				filepath.Join(*candidateRoot, "workspace"),
				*baseRevision, frozen); diffErr == nil {
				_ = writeJSONFile(
					filepath.Join(middleDir, fmt.Sprintf("step-%02d-attempt-%02d-workspace-edits.json", stepNumber, attempt)),
					editsSnapshot)
			}
			report, feedback, err := runFeedbackVerification(
				ctx, *candidateRoot, *contractPath, *verifierImage, task.TaskID, stepNumber,
				step.CheckIDs, attempt, middleDir, assets.Limits, goCacheDir)
			if err != nil {
				return err
			}
			if report.Passed && requireStubEdits && len(materializedStubs) > 0 {
				untouched, stubErr := untouchedMaterializedStubs(
					filepath.Join(*candidateRoot, "workspace"), stepWorkspaceBefore, materializedStubs)
				if stubErr != nil {
					return stubErr
				}
				if len(untouched) == len(materializedStubs) {
					report.Passed = false
					feedback = fmt.Sprintf(
						"Starter scaffold stub file(s) were not modified: %s. Edit the stub files in place with real implementations before finishing this step.",
						strings.Join(untouched, ", "))
				}
			}
			if report.Passed && requireUnitTests {
				goTestLogPath := filepath.Join(middleDir, fmt.Sprintf("feedback-step-%02d-attempt-%02d", stepNumber, attempt), "out", "logs", "go-test.log")
				if data, readErr := os.ReadFile(goTestLogPath); readErr == nil {
					if covFeedback := checkStepCoverage(string(data), step.EditablePaths, minStepCoveragePercent); covFeedback != "" {
						report.Passed = false
						feedback = covFeedback
					}
				}
			}
			feedbackErr := error(nil)
			if !report.Passed {
				feedbackErr = fmt.Errorf("networkless feedback checks failed")
			}
			if err := writeAttemptArtifact(middleDir, fmt.Sprintf("step-%02d-feedback", stepNumber), attempt,
				feedbackEvidenceJSON(report), feedbackErr); err != nil {
				return err
			}
			if report.Passed {
				fmt.Fprintf(os.Stderr, "gossoon: step %d attempt %d: all checks passed\n", stepNumber, attempt)
				stepPassed = true
				break
			}
			// Quoted: test output comes from generated code and must not reach the log as raw lines.
			fmt.Fprintf(os.Stderr, "gossoon: step %d attempt %d: checks failed: %.300q\n", stepNumber, attempt, feedback)
			currentSnapshot, snapErr := snapshotWorkspace(filepath.Join(*candidateRoot, "workspace"))
			if snapErr != nil {
				return snapErr
			}
			normalizedFeedback := normalizeFeedbackForComparison(feedback)
			repeatedNoProgress := attempt > 1 && normalizedFeedback == previousFeedback && workspaceSnapshotsEqual(currentSnapshot, previousSnapshot)
			if repeatedNoProgress && (usedFreshRecovery || attempt == assets.Limits.MaxAttemptsPerStep) {
				return fmt.Errorf("step %d made no workspace changes and repeated the same verification failure on attempt %d:\n%s",
					stepNumber, attempt, feedback)
			}
			previousFeedback = normalizedFeedback
			previousSnapshot = currentSnapshot
			if attempt == assets.Limits.MaxAttemptsPerStep {
				return fmt.Errorf("step %d exhausted %d implementation attempts; last feedback:\n%s",
					stepNumber, attempt, feedback)
			}
			failure := feedback
			if notSaved != "" {
				failure += "\n\nFrom your previous reply:\n" + notSaved
			}
			if repeatedNoProgress {
				usedFreshRecovery = true
				failure += "\n\nYour previous reply changed nothing. Use a different approach."
			}
			retry := retryProfile(profile, attempt+1)
			isFirstCompileError := attempt == 1 && !repeatedNoProgress && strings.Contains(feedback, "[build failed]")
			if !isFirstCompileError {
				retry.EnableThinking = retry.EnableThinking || retry.RetryThinking
			}
			notSaved, err = generate(retry, failure)
			if err != nil {
				return err
			}
			if err := validateStepWorkspaceChanges(
				filepath.Join(*candidateRoot, "workspace"), stepWorkspaceBefore, step, frozen); err != nil {
				return fmt.Errorf("step %d violated its edit boundary: %w", stepNumber, err)
			}
		}
		if !stepPassed {
			return fmt.Errorf("step %d did not pass feedback checks", stepNumber)
		}
		if err := removeUntouchedStarterFiles(*candidateRoot, stepWorkspaceBefore, append(append([]string(nil), starterTestFiles...), plannedImplStubs...)); err != nil {
			return err
		}
	}
	edits, err := synthesizeWorkspaceEdits(
		filepath.Join(*baseRoot, "workspace"),
		filepath.Join(*candidateRoot, "workspace"),
		*baseRevision, frozen)
	if err != nil {
		return err
	}
	if len(edits) == 0 {
		return fmt.Errorf("work produced no candidate edits")
	}
	summary := "implemented all approved contract steps"
	if *stepFlag > 0 {
		summary = fmt.Sprintf("implemented approved contract step %d of %d", *stepFlag, len(contract.Steps))
	}
	return writeJSONFile(*proposalPath, contracts.DoerResult{
		Status:   "ready_for_verification",
		Summary:  summary,
		Edits:    edits,
		CheckIDs: verification.IDs(),
	})
}

func loadTask(path string) (contracts.Task, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return contracts.Task{}, nil, err
	}
	var task contracts.Task
	if err := config.Decode(data, &task); err != nil {
		return contracts.Task{}, nil, err
	}
	if err := task.Validate(); err != nil {
		return contracts.Task{}, nil, err
	}
	return task, data, nil
}

func newInferenceClient(assets controller.Assets, endpoint string) inference.Client {
	return inference.Client{
		Endpoint: endpoint, MaxInput: assets.Limits.MaxInferenceInputBytes,
		MaxOutput: assets.Limits.MaxInferenceOutputBytes, SafetyTokens: 512,
	}
}

func startToolConversation(ctx context.Context, client *inference.Client, profile config.Profile,
	systemPrompt, userPrompt, workspaceDir string, allowed []string, limits config.Limits) ([]inference.Message, error) {
	conversation := []inference.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}
	return runToolLoop(ctx, client, profile, conversation, workspaceDir, allowed, limits)
}

type mcpToolScope struct {
	allowedWriteDirs []string
	frozenPaths      map[string]bool
	suggestedFile    string
	requireGoTest    bool
	autoOverwrite    bool
	firstRoundTool   string
	maxRounds        int
	maxTurnTokens    int
	candidateRoot    string
	verifierImage    string
	goCacheDir       string
	checkTimeout     time.Duration
	stubFiles        map[string]string
	earlierFiles     map[string]string
}

// readEarlierGoFiles returns the non-frozen Go files already in the editable
// directories, keyed by workspace-relative path.
func readEarlierGoFiles(candidateRoot string, editablePaths []string, frozen map[string]string) (map[string]string, error) {
	files := map[string]string{}
	for _, editable := range editablePaths {
		err := filepath.WalkDir(filepath.Join(candidateRoot, filepath.FromSlash(editable)),
			func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil || d.IsDir() || !d.Type().IsRegular() || !strings.HasSuffix(p, ".go") {
					return walkErr
				}
				rel, err := filepath.Rel(candidateRoot, p)
				if err != nil {
					return err
				}
				repoPath := filepath.ToSlash(rel)
				if _, isFrozen := frozen[repoPath]; isFrozen {
					return nil
				}
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				files[stripWorkspacePrefix(repoPath)] = string(data)
				return nil
			})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func retryProfile(base config.Profile, attempt int) config.Profile {
	p := base
	if attempt > 1 {
		p.Temperature += 0.3 * float64(attempt-1)
		if p.Temperature > 1.0 {
			p.Temperature = 1.0
		}
	}
	return p
}

func materializeStepScaffold(candidateRoot string, scaffoldFiles []contracts.ScaffoldFile,
	step contracts.Step, allSteps []contracts.Step, frozen map[string]string) ([]string, error) {
	if len(scaffoldFiles) == 0 {
		return nil, nil
	}
	var materialized []string
	for _, sf := range scaffoldFiles {
		if _, isFrozen := frozen[sf.Path]; isFrozen {
			continue
		}
		if !pathWithinEditablePaths(sf.Path, step.EditablePaths) {
			continue
		}
		if claimedByMoreSpecificStep(sf.Path, step, allSteps) {
			continue
		}
		abs := filepath.Join(candidateRoot, filepath.FromSlash(sf.Path))
		if _, err := os.Stat(abs); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat scaffold target %s: %w", sf.Path, err)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, fmt.Errorf("create scaffold dir for %s: %w", sf.Path, err)
		}
		if err := os.WriteFile(abs, []byte(sf.Content), 0o600); err != nil {
			return nil, fmt.Errorf("write scaffold file %s: %w", sf.Path, err)
		}
		materialized = append(materialized, sf.Path)
	}
	sort.Strings(materialized)
	return materialized, nil
}

func longestEditableMatchLen(repoPath string, editablePaths []string) int {
	best := 0
	for _, editable := range editablePaths {
		trimmed := strings.TrimSuffix(editable, "/")
		if trimmed == "workspace" || repoPath == trimmed || strings.HasPrefix(repoPath, trimmed+"/") {
			if len(trimmed) > best {
				best = len(trimmed)
			}
		}
	}
	return best
}

func claimedByMoreSpecificStep(repoPath string, current contracts.Step, allSteps []contracts.Step) bool {
	currentLen := longestEditableMatchLen(repoPath, current.EditablePaths)
	for _, other := range allSteps {
		if other.ID == current.ID {
			continue
		}
		if longestEditableMatchLen(repoPath, other.EditablePaths) > currentLen {
			return true
		}
	}
	return false
}

func pathWithinEditablePaths(repoPath string, editablePaths []string) bool {
	for _, editable := range editablePaths {
		if editable == "workspace" || repoPath == editable ||
			strings.HasPrefix(repoPath, strings.TrimSuffix(editable, "/")+"/") {
			return true
		}
	}
	return false
}

func untouchedMaterializedStubs(workspaceRoot string, before map[string]string, materialized []string) ([]string, error) {
	after, err := snapshotWorkspace(workspaceRoot)
	if err != nil {
		return nil, err
	}
	var untouched []string
	for _, repoPath := range materialized {
		if beforeDigest, ok := before[repoPath]; ok && after[repoPath] == beforeDigest {
			untouched = append(untouched, repoPath)
		}
	}
	return untouched, nil
}

func stepRequiresUnitTests(stepNumber int, tests []contracts.TestFile) bool {
	for _, tf := range tests {
		if tf.Step == stepNumber && strings.Contains(tf.Content, "runnable non-frozen Test*") {
			return true
		}
	}
	return false
}

func stepHasBehavioralUnitTests(stepNumber int, tests []contracts.TestFile) bool {
	for _, tf := range tests {
		if tf.Step != stepNumber {
			continue
		}
		if strings.Contains(tf.Content, "runnable non-frozen Test*") {
			continue
		}
		if _, isLayout := contracts.LayoutFromTest(tf.Content); isLayout {
			continue
		}
		if strings.Contains(tf.Content, `exec.Command("go", "run", "."`) {
			continue
		}
		if strings.Contains(tf.Content, `"expected file %q: %v"`) ||
			strings.Contains(tf.Content, `"expected directory %q: %v"`) ||
			strings.Contains(tf.Content, `"%q missing expected text %q"`) {
			continue
		}
		return true
	}
	return false
}

func stepForPlannedMaterialization(step contracts.Step, includeTestFiles bool) contracts.Step {
	if includeTestFiles || len(step.PlannedFiles) == 0 {
		return step
	}
	filtered := make([]string, 0, len(step.PlannedFiles))
	for _, pf := range step.PlannedFiles {
		if strings.HasSuffix(pf, "_test.go") {
			continue
		}
		filtered = append(filtered, pf)
	}
	step.PlannedFiles = filtered
	return step
}

func isCmdPackageDir(repoDir string) bool {
	clean := filepath.ToSlash(filepath.Clean(repoDir))
	return filepath.Base(filepath.Dir(clean)) == "cmd"
}

const cmdMainStarterStub = `package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out, errOut io.Writer) error {
	return nil
}
`

// materializePlannedFiles pre-creates files declared in step.PlannedFiles (and
// a testable main.go skeleton for any empty cmd/<app> editable directory) so
// the worker edits known files in place instead of inventing colliding paths.
func materializePlannedFiles(candidateRoot string, step contracts.Step, frozen map[string]string) ([]string, []string, error) {
	candidates := make([]string, 0, len(step.PlannedFiles)+len(step.EditablePaths))
	seen := make(map[string]bool, len(step.PlannedFiles)+len(step.EditablePaths))
	addCandidate := func(p string) {
		clean := filepath.ToSlash(filepath.Clean(p))
		if !seen[clean] {
			seen[clean] = true
			candidates = append(candidates, clean)
		}
	}
	for _, pf := range step.PlannedFiles {
		addCandidate(pf)
	}
	for _, editable := range step.EditablePaths {
		if !isCmdPackageDir(editable) {
			continue
		}
		absDir := filepath.Join(candidateRoot, filepath.FromSlash(editable))
		entries, err := os.ReadDir(absDir)
		hasImplGo := false
		if err == nil {
			for _, entry := range entries {
				name := entry.Name()
				if !entry.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
					hasImplGo = true
					break
				}
			}
		}
		if !hasImplGo {
			addCandidate(editable + "/main.go")
		}
	}
	var implStubs, testFiles []string
	for _, repoPath := range candidates {
		if _, isFrozen := frozen[repoPath]; isFrozen {
			continue
		}
		if !pathWithinEditablePaths(repoPath, step.EditablePaths) {
			continue
		}
		abs := filepath.Join(candidateRoot, filepath.FromSlash(repoPath))
		if _, err := os.Stat(abs); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("stat planned file %s: %w", repoPath, err)
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, nil, fmt.Errorf("create dir for planned file %s: %w", repoPath, err)
		}
		var content string
		dir := filepath.ToSlash(filepath.Dir(repoPath))
		base := path.Base(repoPath)
		switch {
		case base == "main.go" && isCmdPackageDir(dir):
			content = cmdMainStarterStub
		case strings.HasSuffix(base, ".go"):
			content = fmt.Sprintf("package %s\n", inferGoPackageName(dir))
		default:
			content = ""
		}
		if err := os.WriteFile(abs, []byte(content), 0o600); err != nil {
			return nil, nil, fmt.Errorf("write planned file %s: %w", repoPath, err)
		}
		if strings.HasSuffix(base, "_test.go") {
			testFiles = append(testFiles, repoPath)
		} else {
			implStubs = append(implStubs, repoPath)
		}
	}
	sort.Strings(implStubs)
	sort.Strings(testFiles)
	return implStubs, testFiles, nil
}

func materializeStarterUnitTestFiles(candidateRoot string, step contracts.Step, stepNumber int,
	tests []contracts.TestFile, frozen map[string]string) ([]string, error) {
	if !stepRequiresUnitTests(stepNumber, tests) {
		return nil, nil
	}
	var created []string
	for _, editable := range step.EditablePaths {
		if editable == "workspace" {
			continue
		}
		absDir := filepath.Join(candidateRoot, filepath.FromSlash(editable))
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return nil, fmt.Errorf("read editable dir %s: %w", editable, err)
		}
		hasNonFrozenTest := false
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			repoPath := editable + "/" + entry.Name()
			if _, isFrozen := frozen[repoPath]; !isFrozen {
				hasNonFrozenTest = true
				break
			}
		}
		if hasNonFrozenTest {
			continue
		}
		pkgName := inferGoPackageName(editable)
		repoPath := editable + "/" + pkgName + "_test.go"
		if _, isFrozen := frozen[repoPath]; isFrozen {
			continue
		}
		absFile := filepath.Join(candidateRoot, filepath.FromSlash(repoPath))
		if _, err := os.Stat(absFile); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat starter unit test %s: %w", repoPath, err)
		}
		content := fmt.Sprintf("package %s\n", pkgName)
		if err := os.WriteFile(absFile, []byte(content), 0o600); err != nil {
			return nil, fmt.Errorf("write starter unit test %s: %w", repoPath, err)
		}
		created = append(created, repoPath)
	}
	sort.Strings(created)
	return created, nil
}

func removeUntouchedStarterFiles(candidateRoot string, before map[string]string, starterFiles []string) error {
	if len(starterFiles) == 0 {
		return nil
	}
	untouched, err := untouchedMaterializedStubs(filepath.Join(candidateRoot, "workspace"), before, starterFiles)
	if err != nil {
		return err
	}
	for _, repoPath := range untouched {
		abs := filepath.Join(candidateRoot, filepath.FromSlash(repoPath))
		if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// materializeLayout creates the folders and documentation a layout-only step is
// tested for. It reports false when the step's tests need anything else, or when
// nothing was missing, so that the model still runs and produces the change.
func materializeLayout(candidateRoot string, stepNumber int, title string, tests []contracts.TestFile) (bool, error) {
	changed := false
	for _, test := range tests {
		if test.Step != stepNumber {
			continue
		}
		layout, ok := contracts.LayoutFromTest(test.Content)
		if !ok {
			return false, nil
		}
		base := filepath.Join(candidateRoot, filepath.FromSlash(path.Dir(test.Path)))
		for _, dir := range layout.Dirs {
			full := filepath.Join(base, dir)
			if _, err := os.Stat(full); errors.Is(err, os.ErrNotExist) {
				changed = true
			}
			if err := os.MkdirAll(full, 0o755); err != nil {
				return false, err
			}
		}
		for _, doc := range layout.Docs {
			target := filepath.Join(base, doc.Path)
			data, err := os.ReadFile(target)
			missing := errors.Is(err, os.ErrNotExist)
			if missing {
				data = []byte("# " + title + "\n")
			} else if err != nil {
				return false, err
			}
			text := string(data)
			for _, phrase := range doc.Contains {
				if !strings.Contains(strings.ToLower(text), strings.ToLower(phrase)) {
					text = strings.TrimRight(text, "\n") + "\n\n" + phrase + "\n"
				}
			}
			if !missing && text == string(data) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return false, err
			}
			if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
				return false, err
			}
			changed = true
		}
	}
	return changed, nil
}

type mcpToolOutcome struct {
	lastRejectErr       error
	lastRejectedPath    string
	lastRejectedContent string
}

func runToolLoop(ctx context.Context, client *inference.Client, profile config.Profile,
	conversation []inference.Message, workspaceDir string, allowed []string, limits config.Limits) ([]inference.Message, error) {
	return runToolLoopScoped(ctx, client, profile, conversation, workspaceDir, allowed, limits, mcpToolScope{})
}

func runToolLoopScoped(ctx context.Context, client *inference.Client, profile config.Profile,
	conversation []inference.Message, workspaceDir string, allowed []string, limits config.Limits,
	scope mcpToolScope) ([]inference.Message, error) {
	messages, _, err := runToolLoopScopedWithOutcome(ctx, client, profile, conversation, workspaceDir, allowed, limits, scope)
	return messages, err
}

func runToolLoopScopedWithOutcome(ctx context.Context, client *inference.Client, profile config.Profile,
	conversation []inference.Message, workspaceDir string, allowed []string, limits config.Limits,
	scope mcpToolScope) ([]inference.Message, mcpToolOutcome, error) {
	server, err := mcpserver.New(workspaceDir, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		return nil, mcpToolOutcome{}, err
	}
	maxRounds := limits.MaxModelRounds
	if scope.maxRounds > 0 && scope.maxRounds < maxRounds {
		maxRounds = scope.maxRounds
	}
	executor := newLocalExecutor(server, workspaceDir, scope)
	messages, toolCalls, err := client.RunToolLoop(ctx, profile, conversation, inference.ToolLoopOptions{
		Prefix:         "coreutils_",
		AllowedTools:   allowed,
		MaxRounds:      maxRounds,
		MaxToolCalls:   limits.MaxToolCalls,
		MaxTurnTokens:  scope.maxTurnTokens,
		FirstRoundTool: scope.firstRoundTool,
		LocalExecutor:  executor,
	})
	fmt.Fprintf(os.Stderr, "gossoon: MCP tool phase finished (%d tool call(s))\n", toolCalls)
	return messages, mcpToolOutcome{
		lastRejectErr:       executor.lastRejectErr,
		lastRejectedPath:    executor.lastRejectedPath,
		lastRejectedContent: executor.lastRejectedContent,
	}, err
}

func newLocalExecutor(server *mcpserver.Server, workspaceDir string, scope mcpToolScope) *localMCPExecutor {
	return &localMCPExecutor{
		server:           server,
		workspaceDir:     workspaceDir,
		candidateRoot:    scope.candidateRoot,
		verifierImage:    scope.verifierImage,
		goCacheDir:       scope.goCacheDir,
		checkTimeout:     scope.checkTimeout,
		allowedWriteDirs: scope.allowedWriteDirs,
		frozenPaths:      scope.frozenPaths,
		stubFiles:        scope.stubFiles,
		earlierFiles:     scope.earlierFiles,
		suggestedFile:    scope.suggestedFile,
		requireGoTest:    scope.requireGoTest,
		autoOverwrite:    scope.autoOverwrite,
	}
}

func inferGoPackageName(editablePath string) string {
	clean := filepath.ToSlash(filepath.Clean(editablePath))
	if clean == "" || clean == "." || clean == "workspace" {
		return "main"
	}
	if filepath.Base(filepath.Dir(clean)) == "cmd" {
		return "main"
	}
	base := filepath.Base(clean)
	var b strings.Builder
	for i, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	name := strings.ToLower(b.String())
	if name == "" {
		return "main"
	}
	return name
}

func detectWrittenStepTest(workspaceRoot string, step contracts.DraftStep,
	used map[string]bool, before map[string]string, targetToolPath string) (contracts.StepTestResult, error) {
	after, err := snapshotWorkspace(workspaceRoot)
	if err != nil {
		return contracts.StepTestResult{}, err
	}
	var changed []string
	for path, digest := range after {
		if before[path] != digest {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	if len(changed) == 0 {
		return contracts.StepTestResult{}, fmt.Errorf("no test file was written; call coreutils_write_file with path %q and runnable Go test code", targetToolPath)
	}
	if len(changed) != 1 {
		return contracts.StepTestResult{}, fmt.Errorf("planner session wrote %d files (%s); expected exactly one *_test.go file", len(changed), strings.Join(changed, ", "))
	}
	result := contracts.StepTestResult{
		Status:  "ready",
		Summary: step.Summary,
		Path:    changed[0],
	}
	if err := validateStepTestResult(result, step, workspaceRoot, used, before); err != nil {
		return result, err
	}
	return result, nil
}

var fencedGoBlockRe = regexp.MustCompile("(?s)```(?:go|golang)?\\s*\\n(.*?)\\n```")

// tryRecoverFencedGoTest extracts a Go test from the last assistant message
// when the model emitted a fenced code block instead of invoking write_file,
// runs the full CleanupSource -> NormalizeGoTestPaths -> ValidateGoTest
// pipeline, and writes it to the authoritative targetToolPath inside workspaceRoot.
func tryRecoverFencedGoTest(workspaceRoot, targetToolPath string, messages []inference.Message) (bool, error) {
	if len(messages) == 0 {
		return false, nil
	}
	last := messages[len(messages)-1]
	if last.Role != "assistant" || strings.TrimSpace(last.Content) == "" {
		return false, nil
	}
	match := fencedGoBlockRe.FindStringSubmatch(last.Content)
	if match == nil {
		return false, nil
	}
	code := strings.TrimSpace(match[1]) + "\n"
	clean := filepath.ToSlash(filepath.Clean(targetToolPath))
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") || !strings.HasSuffix(clean, "_test.go") {
		return false, nil
	}
	if cleaned, err := goquality.CleanupSource(clean, code); err == nil && cleaned.Changed {
		code = cleaned.Content
	} else if norm, ok := contracts.NormalizeGoTestImports(clean, code); ok {
		code = norm
	}
	if normPaths, ok := contracts.NormalizeGoTestPaths(clean, code); ok {
		code = normPaths
	}
	if err := contracts.ValidateGoTest(clean, code); err != nil {
		return false, formatGoTestRejection(targetToolPath, err)
	}
	absPath := filepath.Join(workspaceRoot, filepath.FromSlash(clean))
	if err := writeFile(absPath, []byte(code), 0o600); err != nil {
		return false, err
	}
	fmt.Fprintf(os.Stderr, "gossoon: recovered Go test from assistant code block into %q\n", clean)
	return true, nil
}

func withFinalInstruction(messages []inference.Message, instruction string) []inference.Message {
	result := append([]inference.Message(nil), messages...)
	result = append(result, inference.Message{Role: "user", Content: instruction})
	return result
}

func validateStepTestResult(result contracts.StepTestResult, step contracts.DraftStep, workspaceRoot string,
	used map[string]bool, before map[string]string) error {
	if result.Status != "ready" {
		return fmt.Errorf("test status is %q", result.Status)
	}
	if strings.TrimSpace(result.Summary) == "" {
		return fmt.Errorf("test summary is empty")
	}
	clean := filepath.ToSlash(filepath.Clean(result.Path))
	if clean != result.Path || !strings.HasPrefix(clean, "workspace/") || !strings.HasSuffix(clean, "_test.go") {
		return fmt.Errorf("test path %q is not a workspace Go test path", result.Path)
	}
	if step.EditablePath != "workspace" &&
		!strings.HasPrefix(clean, strings.TrimSuffix(step.EditablePath, "/")+"/") {
		return fmt.Errorf("test path %q is outside %q", clean, step.EditablePath)
	}
	if used[clean] {
		return fmt.Errorf("test path %q is already assigned to another step", clean)
	}
	relative := strings.TrimPrefix(clean, "workspace/")
	path := filepath.Join(workspaceRoot, filepath.FromSlash(relative))
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("written test %q is unavailable: %w", clean, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("written test %q is not a regular file", clean)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := contracts.ValidateGoTest(clean, string(content)); err != nil {
		return fmt.Errorf("written test %q is not runnable: %w", clean, err)
	}
	if before != nil {
		after, err := snapshotWorkspace(workspaceRoot)
		if err != nil {
			return err
		}
		changed := make(map[string]bool)
		for path, digest := range before {
			if after[path] != digest {
				changed[path] = true
			}
		}
		for path, digest := range after {
			if before[path] != digest {
				changed[path] = true
			}
		}
		if len(changed) != 1 || !changed[clean] {
			return fmt.Errorf("planner session changed %d files; expected only %q", len(changed), clean)
		}
		if _, existed := before[clean]; existed {
			return fmt.Errorf("test %q already existed before this planner session", clean)
		}
	}
	return nil
}

func ensureWorkspaceDir(workspaceRoot, editablePath string) error {
	clean := filepath.ToSlash(filepath.Clean(editablePath))
	if clean != editablePath || (clean != "workspace" && !strings.HasPrefix(clean, "workspace/")) {
		return fmt.Errorf("non-workspace path %q", editablePath)
	}
	if clean == "workspace" {
		return nil
	}
	relative := strings.TrimPrefix(clean, "workspace/")
	current := workspaceRoot
	for _, part := range strings.Split(relative, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("path %q traverses symlink", editablePath)
			}
			if !info.IsDir() {
				return nil
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Mkdir(current, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func snapshotWorkspace(root string) (map[string]string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("workspace contains symlink %q", path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files["workspace/"+filepath.ToSlash(relative)] = evidence.HashBytes(content)
		return nil
	})
	return files, err
}

func validateStepWorkspaceChanges(root string, before map[string]string, step contracts.Step,
	frozen map[string]string) error {
	after, err := snapshotWorkspace(root)
	if err != nil {
		return err
	}
	changed := make(map[string]bool)
	for path, digest := range before {
		if after[path] != digest {
			changed[path] = true
		}
	}
	for path, digest := range after {
		if before[path] != digest {
			changed[path] = true
		}
	}
	for path := range changed {
		if _, ok := frozen[path]; ok {
			return fmt.Errorf("frozen acceptance test %q changed", path)
		}
		allowed := false
		for _, editable := range step.EditablePaths {
			if path == editable || strings.HasPrefix(path, strings.TrimSuffix(editable, "/")+"/") {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("path %q is outside assigned editable paths", path)
		}
	}
	return nil
}

func validateWorkResult(result contracts.WorkResult) error {
	if result.Status != "ready_for_verification" {
		return fmt.Errorf("work status is %q", result.Status)
	}
	if strings.TrimSpace(result.Summary) == "" {
		return fmt.Errorf("work summary is empty")
	}
	return nil
}

func freezeAcceptanceFiles(root string, contract contracts.Contract) error {
	for _, test := range contract.TestFiles {
		path := filepath.Join(root, filepath.FromSlash(test.Path))
		if _, err := os.Stat(path); err == nil {
			if err := os.Chmod(path, 0o444); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func unlockAcceptanceFiles(root string, contract contracts.Contract) error {
	for _, test := range contract.TestFiles {
		path := filepath.Join(root, filepath.FromSlash(test.Path))
		if _, err := os.Stat(path); err == nil {
			if err := os.Chmod(path, 0o600); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func runFeedbackVerification(ctx context.Context, candidateRoot, contractPath, verifierImage, taskID string, step int,
	checkIDs []string, attempt int, artifactDir string, limits config.Limits, goCacheDir ...string) (evidence.Report, string, error) {
	absCandidateRoot, err := filepath.Abs(candidateRoot)
	if err != nil {
		return evidence.Report{}, "", fmt.Errorf("resolve candidate root %q: %w", candidateRoot, err)
	}
	absArtifactDir, err := filepath.Abs(artifactDir)
	if err != nil {
		return evidence.Report{}, "", fmt.Errorf("resolve artifact dir %q: %w", artifactDir, err)
	}
	feedbackDir := filepath.Join(absArtifactDir, fmt.Sprintf("feedback-step-%02d-attempt-%02d", step, attempt))
	if err := os.RemoveAll(feedbackDir); err != nil {
		return evidence.Report{}, "", err
	}
	inputDir := filepath.Join(feedbackDir, "input")
	outDir := filepath.Join(feedbackDir, "out")
	if err := os.MkdirAll(inputDir, 0o755); err != nil {
		return evidence.Report{}, "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return evidence.Report{}, "", err
	}
	contractData, err := os.ReadFile(contractPath)
	if err != nil {
		return evidence.Report{}, "", err
	}
	if err := os.WriteFile(filepath.Join(inputDir, "contract.json"), contractData, 0o444); err != nil {
		return evidence.Report{}, "", err
	}
	treeHash, err := evidence.HashTree(absCandidateRoot)
	if err != nil {
		return evidence.Report{}, "", err
	}
	uid := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	cidFile := filepath.Join(feedbackDir, "container-id")
	args, err := feedbackDockerArgs(cidFile, uid, absCandidateRoot, inputDir, outDir, verifierImage, taskID, treeHash, step, checkIDs, limits, goCacheDir...)
	if err != nil {
		return evidence.Report{}, "", err
	}
	command := exec.CommandContext(ctx, "docker", args...)
	defer stopDockerContainer(cidFile)
	combined, err := command.CombinedOutput()
	if err != nil {
		return evidence.Report{}, "", fmt.Errorf("run networkless feedback: %w: %s", err, combined)
	}
	evidenceData, err := os.ReadFile(filepath.Join(outDir, "evidence.json"))
	if err != nil {
		return evidence.Report{}, "", err
	}
	var report evidence.Report
	if err := config.Decode(evidenceData, &report); err != nil {
		return evidence.Report{}, "", err
	}
	var b strings.Builder
	var goTestOutput string
	for _, check := range report.Checks {
		if check.ExitCode == 0 && !check.TimedOut && !check.Truncated {
			continue
		}
		rawOutput := ""
		if check.OutputArtifact != "" {
			if data, readErr := os.ReadFile(filepath.Join(outDir, filepath.FromSlash(check.OutputArtifact))); readErr == nil {
				rawOutput = string(data)
			}
		}
		compressed := compressCheckOutput(check.ID, rawOutput)
		if check.ID == "go-test" {
			goTestOutput = compressed
		}
		if check.ID == "go-vet" && goTestOutput != "" && isRedundantGoVetOutput(goTestOutput, compressed) {
			appendFeedback(&b, fmt.Sprintf("go-vet failed (exit=%d): same compile/vet error(s) already shown in go-test above\n", check.ExitCode))
			continue
		}
		header := fmt.Sprintf("%s failed (exit=%d timed_out=%t truncated=%t):\n",
			check.ID, check.ExitCode, check.TimedOut, check.Truncated)
		appendFeedback(&b, header)
		if compressed != "" {
			appendFeedback(&b, compressed)
			if !strings.HasSuffix(compressed, "\n") {
				appendFeedback(&b, "\n")
			}
		}
	}
	return report, inference.SanitizePromptInput("", []byte(strings.TrimSpace(b.String())), nil), nil
}

func feedbackDockerArgs(cidFile, uid, candidateRoot, inputDir, outDir, verifierImage, taskID, treeHash string,
	step int, checkIDs []string, limits config.Limits, goCacheDir ...string) ([]string, error) {
	absCandidate, err := filepath.Abs(candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve candidate root %q: %w", candidateRoot, err)
	}
	absInput, err := filepath.Abs(inputDir)
	if err != nil {
		return nil, fmt.Errorf("resolve input dir %q: %w", inputDir, err)
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return nil, fmt.Errorf("resolve output dir %q: %w", outDir, err)
	}
	args := []string{
		"run", "--rm",
		"--cidfile", cidFile,
		"--user", uid,
		"--env", "HOME=/tmp",
		"--network=none",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--tmpfs", "/tmp:rw,exec,nosuid,nodev",
		"--env", "GOCACHE=/tmp/go-cache",
		"--env", "GOMODCACHE=/tmp/go-mod",
		"--env", "GOTOOLCHAIN=local",
		"--env", "GOPROXY=off",
		"--volume", absCandidate + ":/src:rw",
		"--volume", absInput + ":/artifacts:ro",
		"--volume", absOut + ":/out:rw",
	}
	if len(goCacheDir) > 0 && strings.TrimSpace(goCacheDir[0]) != "" {
		absCache, err := filepath.Abs(goCacheDir[0])
		if err != nil {
			return nil, fmt.Errorf("resolve go cache dir %q: %w", goCacheDir[0], err)
		}
		args = append(args, "--volume", absCache+":/tmp/go-cache:rw")
	}
	args = append(args,
		"--entrypoint", "/usr/local/bin/gossoon",
		verifierImage, "verify",
		"--root", "/src",
		"--checks", strings.Join(checkIDs, ","),
		"--candidate-sha", treeHash,
		"--contract", "/artifacts/contract.json",
		"--task-id", taskID,
		"--step", fmt.Sprint(step),
		"--out", "/out/evidence.json",
		"--timeout", (time.Duration(limits.CheckTimeoutSeconds) * time.Second).String(),
		"--max-output", fmt.Sprint(1<<20),
		"--log-dir", "/out/logs",
	)
	return args, nil
}

const maxFeedbackBytes = 12 << 10

func appendFeedback(b *strings.Builder, text string) {
	remaining := maxFeedbackBytes - b.Len()
	if remaining <= 0 {
		return
	}
	if len(text) > remaining {
		marker := "... earlier verifier output omitted ...\n"
		if remaining > len(marker) {
			b.WriteString(marker)
			remaining -= len(marker)
		}
		text = text[len(text)-remaining:]
	}
	b.WriteString(text)
}

func stopDockerContainer(cidFile string) {
	data, err := os.ReadFile(cidFile)
	if err != nil {
		return
	}
	id := strings.TrimSpace(string(data))
	if id == "" {
		return
	}
	_ = exec.Command("docker", "stop", id).Run()
}

func orchestrationContext(limits config.Limits) (context.Context, context.CancelFunc, error) {
	minutes := limits.WorkflowTimeoutMinutes - 20
	if minutes < 10 {
		return nil, nil, fmt.Errorf("workflow timeout %d minutes leaves no orchestration budget",
			limits.WorkflowTimeoutMinutes)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(minutes)*time.Minute)
	return ctx, cancel, nil
}

type doerTestFileRef struct {
	Path      string `json:"path"`
	Step      int    `json:"step"`
	CommandID string `json:"command_id"`
}

func marshalDoerInput(_ contracts.Task, contract contracts.Contract) ([]byte, error) {
	refs := make([]doerTestFileRef, len(contract.TestFiles))
	for i, tf := range contract.TestFiles {
		refs[i] = doerTestFileRef{Path: tf.Path, Step: tf.Step, CommandID: tf.CommandID}
	}
	return json.Marshal(struct {
		SchemaVersion   int                        `json:"schema_version"`
		TaskID          string                     `json:"task_id"`
		Steps           []contracts.Step           `json:"steps"`
		AcceptanceTests []contracts.AcceptanceTest `json:"acceptance_tests"`
		TestFiles       []doerTestFileRef          `json:"test_files"`
	}{
		SchemaVersion:   contract.SchemaVersion,
		TaskID:          contract.TaskID,
		Steps:           contract.Steps,
		AcceptanceTests: contract.AcceptanceTests,
		TestFiles:       refs,
	})
}

func compressCheckOutput(checkID, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || checkID != "go-test" {
		return trimmed
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "ok\t") || strings.HasPrefix(line, "ok  \t") ||
			strings.HasPrefix(line, "?\t") || strings.HasPrefix(line, "?   \t") ||
			(strings.HasPrefix(line, "\t") && strings.Contains(line, "coverage: 0.0% of statements")) {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) == 0 {
		return trimmed
	}
	return strings.Join(kept, "\n")
}

func isRedundantGoVetOutput(goTestOut, goVetOut string) bool {
	if strings.TrimSpace(goVetOut) == "" {
		return false
	}
	hasDiagnostic := false
	for _, line := range strings.Split(strings.ReplaceAll(goVetOut, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "# ") || trimmed == "exit status 1" {
			continue
		}
		hasDiagnostic = true
		normalized := strings.TrimPrefix(trimmed, "vet: ")
		if !strings.Contains(goTestOut, normalized) {
			return false
		}
	}
	return hasDiagnostic
}

func writeTokenUsageSummary(middleDir, phase string, usage *inference.TokenUsage) {
	if usage == nil || usage.Requests == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "gossoon: token usage (%s): requests=%d prompt=%d completion=%d total=%d\n",
		phase, usage.Requests, usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens)
	if middleDir != "" {
		_ = writeJSONFile(filepath.Join(middleDir, fmt.Sprintf("token-usage-%s.json", phase)), map[string]any{
			"phase":             phase,
			"requests":          usage.Requests,
			"prompt_tokens":     usage.PromptTokens,
			"completion_tokens": usage.CompletionTokens,
			"total_tokens":      usage.TotalTokens,
		})
	}
}

func listWorkspaceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(relative))
		return nil
	})
	sort.Strings(files)
	return files, err
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(data, '\n'), 0o600)
}

func writeFile(path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, mode)
}

func writeAttemptArtifact(dir, name string, attempt int, raw []byte, resultErr error) error {
	data := map[string]any{
		"attempt": attempt,
		"output":  string(raw),
		"valid":   resultErr == nil,
	}
	if resultErr != nil {
		data["error"] = resultErr.Error()
	}
	return writeJSONFile(filepath.Join(dir, fmt.Sprintf("%s-attempt-%02d.json", name, attempt)), data)
}

func resolveMiddleArtifactDir(outputDir, runGUID, action, taskID string) (string, error) {
	trimmed := strings.TrimSpace(runGUID)
	if trimmed == "" {
		return outputDir, nil
	}
	if len(trimmed) > 64 || trimmed == "." || trimmed == ".." {
		return "", fmt.Errorf("invalid run-guid %q", runGUID)
	}
	for _, r := range trimmed {
		valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.'
		if !valid {
			return "", fmt.Errorf("invalid run-guid %q", runGUID)
		}
	}
	middleDir := filepath.Join(outputDir, "runs", trimmed)
	if err := os.MkdirAll(middleDir, 0o755); err != nil {
		return "", err
	}
	manifest := map[string]any{
		"run_guid":   trimmed,
		"action":     action,
		"task_id":    taskID,
		"started_at": time.Now().UTC().Format(time.RFC3339),
	}
	if err := writeJSONFile(filepath.Join(middleDir, "run-manifest.json"), manifest); err != nil {
		return "", err
	}
	return middleDir, nil
}

func writeStepTestArtifacts(dir string, stepNumber int, tests []contracts.TestFile) error {
	testDir := filepath.Join(dir, fmt.Sprintf("step-%02d-tests", stepNumber))
	for _, test := range tests {
		if test.Step != stepNumber {
			continue
		}
		if err := writeFile(filepath.Join(testDir, filepath.Base(test.Path)), []byte(test.Content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func workspaceSnapshotsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

var goTestTimingRe = regexp.MustCompile(`\b\d+\.\d+s\b`)

var fileSafeGUIDRe = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// stepTestFileName returns a test filename unique to one issue step, such as
// step_01_issue-11_<guid>_test.go. The GUID part is omitted when not supplied.
func stepTestFileName(stepNumber int, taskID, jobGUID string) (string, error) {
	name := fmt.Sprintf("step_%02d_%s", stepNumber, taskID)
	if jobGUID != "" {
		if !fileSafeGUIDRe.MatchString(jobGUID) {
			return "", fmt.Errorf("invalid job-guid %q", jobGUID)
		}
		name += "_" + jobGUID
	}
	return name + "_test.go", nil
}

func normalizeFeedbackForComparison(feedback string) string {
	return goTestTimingRe.ReplaceAllString(strings.TrimSpace(feedback), "0.000s")
}

var (
	pkgTestFuncNameRe = regexp.MustCompile(`func (Test[A-Za-z0-9_]+)\(t \*testing\.T\)`)
	pkgMinGoFilesRe   = regexp.MustCompile(`if implFiles < (\d+)`)
	pkgMinTestsRe     = regexp.MustCompile(`if realTests < (\d+)`)
	pkgPatternsRe     = regexp.MustCompile(`for _, want := range \[\]string\{([^}]+)\}`)
)

func summarizePkgAcceptanceTest(content string) (string, bool) {
	if !strings.Contains(content, "runnable non-frozen Test*") {
		return "", false
	}
	// Only summarize single-test pure pkg AST-gate files; fall back to full
	// source when multiple tests or fs/cli checks share the same file.
	if len(pkgTestFuncNameRe.FindAllString(content, -1)) != 1 ||
		strings.Contains(content, "exec.Command") ||
		strings.Contains(content, "os.ReadFile") {
		return "", false
	}
	var b strings.Builder
	if m := pkgTestFuncNameRe.FindStringSubmatch(content); len(m) == 2 {
		fmt.Fprintf(&b, "- contract test: `%s` (frozen AST gate — do NOT edit this file)\n", m[1])
	}
	if m := pkgMinGoFilesRe.FindStringSubmatch(content); len(m) == 2 {
		fmt.Fprintf(&b, "- min_go_files: %s non-test `.go` implementation file(s)\n", m[1])
	}
	if m := pkgMinTestsRe.FindStringSubmatch(content); len(m) == 2 {
		fmt.Fprintf(&b, "- min_test_funcs: %s runnable `Test*` function(s) with assertions in your own `*_test.go` file\n", m[1])
	}
	if m := pkgPatternsRe.FindStringSubmatch(content); len(m) == 2 {
		fmt.Fprintf(&b, "- require_test_patterns: [%s] (each must appear in a `Test*` or `t.Run` name; spaces/underscores ignored)\n", m[1])
	}
	return strings.TrimSpace(b.String()), true
}

func formatStepAcceptanceTests(stepNumber int, tests []contracts.TestFile) string {
	var b strings.Builder
	for _, test := range tests {
		if test.Step != stepNumber {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		if summary, ok := summarizePkgAcceptanceTest(test.Content); ok {
			fmt.Fprintf(&b, "### %s\n%s", test.Path, summary)
			continue
		}
		fmt.Fprintf(&b, "### %s\n```go\n%s\n```", test.Path, strings.TrimSpace(test.Content))
	}
	return b.String()
}

func feedbackEvidenceJSON(report evidence.Report) []byte {
	data, _ := json.Marshal(report)
	return data
}

const minStepCoveragePercent = 30.0

// checkStepCoverage inspects go test -cover output for tested packages under
// editablePaths and returns feedback if any falls below minCoverage.
func checkStepCoverage(goTestLog string, editablePaths []string, minCoverage float64) string {
	var low []string
	for _, rawLine := range strings.Split(goTestLog, "\n") {
		if !strings.HasPrefix(rawLine, "ok") {
			continue
		}
		fields := strings.Fields(rawLine)
		if len(fields) < 5 {
			continue
		}
		pkg := fields[1]
		if !packageMatchesEditablePaths(pkg, editablePaths) {
			continue
		}
		idx := strings.Index(rawLine, "coverage: ")
		if idx < 0 {
			continue
		}
		rest := rawLine[idx+len("coverage: "):]
		pctStr, _, ok := strings.Cut(rest, "%")
		if !ok {
			continue
		}
		pct, err := strconv.ParseFloat(strings.TrimSpace(pctStr), 64)
		if err != nil {
			continue
		}
		if pct < minCoverage {
			low = append(low, fmt.Sprintf("%s (%.1f%%)", pkg, pct))
		}
	}
	if len(low) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"Unit test coverage is too low for %s (want at least %.1f%% of statements). Write unit tests that execute and assert real package functions instead of empty or tautological stubs.",
		strings.Join(low, ", "), minCoverage)
}

func packageMatchesEditablePaths(pkg string, editablePaths []string) bool {
	for _, editable := range editablePaths {
		clean := strings.Trim(filepath.ToSlash(editable), "/")
		if clean == "" {
			continue
		}
		suffix := "/" + clean
		if pkg == clean || strings.HasSuffix(pkg, suffix) || strings.Contains(pkg, suffix+"/") {
			return true
		}
	}
	return false
}

const maxRejectedTestFeedbackBytes = 4 << 10

func buildDraftRepairPrompt(taskText string, task contracts.Task, previousRaw []byte, lastErr error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n## Previous Draft Validation Error\n%s", taskText, sanitizeAttempt([]byte(lastErr.Error())))
	if trimmed := strings.TrimSpace(string(previousRaw)); trimmed != "" {
		if len(trimmed) > maxRejectedTestFeedbackBytes {
			trimmed = trimmed[:maxRejectedTestFeedbackBytes] + "\n... truncated ..."
		}
		fmt.Fprintf(&b, "\n\n## Previous Draft JSON\n%s", trimmed)
	}
	reqIDs := make([]string, len(task.Requirements))
	for i := range task.Requirements {
		reqIDs[i] = fmt.Sprintf("R%d", i+1)
	}
	fmt.Fprintf(&b, "\n\nRepair the previous draft JSON above so it passes validation. Every requirement ID (%s) MUST appear in at least one step's `requirement_ids` array (for cross-cutting constraints such as stdlib-only or module preservation, add that requirement ID to step 1 or any step that enforces it). Return only the repaired schema-valid draft JSON.",
		strings.Join(reqIDs, ", "))
	return b.String()
}

func buildScaffoldPrompt(taskText, draftText string, lastRaw []byte, lastErr error) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n## Approved Draft\n%s", taskText, draftText)
	if lastErr == nil {
		b.WriteString("\n\nReturn ONLY the schema-valid JSON Go API scaffold for Phase 1.")
		return b.String()
	}
	fmt.Fprintf(&b, "\n\n## Previous Attempt Error\n%s", sanitizeAttempt([]byte(lastErr.Error())))
	if len(lastRaw) > 0 {
		fmt.Fprintf(&b, "\n\n## Previous Rejected Scaffold JSON\n%s", sanitizeAttempt(lastRaw))
	}
	b.WriteString("\n\nFix the reported compiler/validation error and return ONLY the corrected schema-valid JSON Go API scaffold.")
	return b.String()
}

func buildPlannerTestSpecPrompt(assignment string, lastRaw []byte, lastRendered string, lastErr error) string {
	if lastErr == nil {
		return assignment + "\n\nReturn ONLY the schema-valid JSON step test specification."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n## Previous Attempt Error\n%s", assignment, sanitizeAttempt([]byte(lastErr.Error())))
	if strings.TrimSpace(lastRendered) != "" {
		fmt.Fprintf(&b, "\n\n## Previous Rendered Go Test\n%s", formatRejectedGoTestForRetry(lastRendered, lastErr.Error()))
	}
	if len(lastRaw) > 0 {
		fmt.Fprintf(&b, "\n\n## Previous Rejected JSON\n%s", sanitizeAttempt(lastRaw))
	}
	b.WriteString("\n\nFix the reported error and return ONLY the corrected schema-valid JSON step test specification.")
	return b.String()
}

func formatPriorPackageTests(tests []string) string {
	if len(tests) == 0 {
		return ""
	}
	const maxBytes = 4000
	var b strings.Builder
	for _, src := range tests {
		trimmed := strings.TrimSpace(src)
		if trimmed == "" {
			continue
		}
		if b.Len()+len(trimmed)+10 > maxBytes {
			break
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("```go\n")
		b.WriteString(trimmed)
		b.WriteString("\n```")
	}
	return b.String()
}

func buildPlannerTestPrompt(assignment, targetToolPath, pkgName string, lastErr error, lastRejectedPath, lastRejectedContent string) string {
	if lastErr == nil {
		return assignment
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\n## Previous Attempt Error\n%s", assignment, sanitizeAttempt([]byte(lastErr.Error())))
	if strings.HasSuffix(lastRejectedPath, "_test.go") && strings.TrimSpace(lastRejectedContent) != "" {
		fmt.Fprintf(&b, "\n\n## Previous Rejected File (%s)\n%s",
			lastRejectedPath, formatRejectedGoTestForRetry(lastRejectedContent, lastErr.Error()))
		if strings.Contains(lastErr.Error(), "string literal not terminated") &&
			!strings.Contains(lastErr.Error(), "raw string literal not terminated") {
			fmt.Fprintf(&b, "\n\nNote: Go double-quoted `\"...\"` strings cannot contain raw newlines. Replace any multi-line `\"...\"` string with a backtick raw string literal (`` `...` ``) or `strings.Join([]string{...}, \"\\n\")` (remember that `\\n` inside JSON tool arguments becomes a real newline, so use `\\\\n` in JSON for an escaped newline inside `\"...\"`).")
		}
		fmt.Fprintf(&b, "\n\nRepair the reported error in the Go test above and call coreutils_write_file now with path %q. The file must start with `package %s`, import `\"testing\"`, use only the Go standard library, and define at least one non-empty `func Test...(t *testing.T)` with assertions (`t.Errorf` or `t.Fatalf`). Do not write implementation-only code or `// +build ignore`.",
			targetToolPath, pkgName)
		return b.String()
	}
	if lastRejectedPath != "" && !strings.HasSuffix(lastRejectedPath, "_test.go") {
		if strings.HasSuffix(lastRejectedPath, ".go") {
			fmt.Fprintf(&b, "\n\nDo NOT write implementation file %q. You are in the PLANNING phase—implementation files are written later by the executor. Call coreutils_write_file now with path %q and a concise Go acceptance test in `package %s` that imports `\"testing\"` and defines at least one non-empty `func Test...(t *testing.T)` with assertions (`t.Errorf` or `t.Fatalf`).",
				lastRejectedPath, targetToolPath, pkgName)
			return b.String()
		}
		fmt.Fprintf(&b, "\n\nDo NOT write %q directly. For documentation or non-code steps, write a Go test file at %q in `package %s` that reads the target file on disk (for example `os.ReadFile`) and asserts the required content with `t.Errorf` or `t.Fatalf`.",
			lastRejectedPath, targetToolPath, pkgName)
		return b.String()
	}
	fmt.Fprintf(&b, "\n\nCall coreutils_write_file now with path %q and a concise, syntactically valid Go test file in `package %s` that imports `\"testing\"` and defines at least one non-empty `func Test...(t *testing.T)` with assertions (`t.Errorf` or `t.Fatalf`). Do not write implementation-only code or `// +build ignore`.",
		targetToolPath, pkgName)
	return b.String()
}

var goErrorLineRe = regexp.MustCompile(`(?:\.go:|line )(\d+)`)

func formatRejectedGoTestForRetry(content, errText string) string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	var b strings.Builder
	truncated := false
	shownLines := 0
	for i, line := range lines {
		entry := fmt.Sprintf("%d: %s\n", i+1, line)
		if b.Len()+len(entry) > maxRejectedTestFeedbackBytes {
			truncated = true
			break
		}
		b.WriteString(entry)
		shownLines = i + 1
	}
	if truncated {
		errLine := 0
		if match := goErrorLineRe.FindStringSubmatch(errText); len(match) == 2 {
			fmt.Sscan(match[1], &errLine)
		}
		if errLine > shownLines && errLine <= len(lines) {
			b.Reset()
			headEnd := min(15, len(lines))
			for i := 0; i < headEnd; i++ {
				fmt.Fprintf(&b, "%d: %s\n", i+1, lines[i])
			}
			winStart := max(headEnd, errLine-21)
			winEnd := min(len(lines), errLine+15)
			if winStart > headEnd {
				b.WriteString("... earlier or remaining rejected test lines omitted ...\n")
			}
			for i := winStart; i < winEnd; i++ {
				entry := fmt.Sprintf("%d: %s\n", i+1, lines[i])
				if b.Len()+len(entry) > maxRejectedTestFeedbackBytes {
					break
				}
				b.WriteString(entry)
			}
			if winEnd < len(lines) {
				b.WriteString("... earlier or remaining rejected test lines omitted ...")
			}
		} else {
			b.WriteString("... earlier or remaining rejected test lines omitted ...")
		}
	}
	return inference.SanitizePromptInput("", []byte(strings.TrimRight(b.String(), "\n")), nil)
}

func sanitizeAttempt(data []byte) string {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return "(no model output)"
	}
	return inference.SanitizePromptInput("", data, nil)
}
