package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/controller"
	"github.com/groovy-sky/gossoon/internal/evidence"
	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/inference"
	"github.com/groovy-sky/gossoon/internal/issues"
	"github.com/groovy-sky/gossoon/internal/mcpserver"
	"github.com/groovy-sky/gossoon/internal/state"
	"github.com/groovy-sky/gossoon/internal/tools"
	"github.com/groovy-sky/gossoon/internal/verification"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gossoon:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: gossoon <validate|start|task-guid|task-from-issue|resolve-issue|transition|validate-contract|infer|apply-proposal|materialize-acceptance|hash-tree|verify|validate-evidence|persist-initial|persist-approval|persist-step|persist-evaluation|watchdog|list-checks>")
	}
	switch args[0] {
	case "validate":
		return runValidate(args[1:])
	case "start":
		return runStart(args[1:])
	case "task-guid":
		return runTaskGUID(args[1:])
	case "task-from-issue":
		return runTaskFromIssue(args[1:])
	case "resolve-issue":
		return runResolveIssue(args[1:])
	case "transition":
		return runTransition(args[1:])
	case "validate-contract":
		return runValidateContract(args[1:])
	case "infer":
		return runInfer(args[1:])
	case "apply-proposal":
		return runApplyProposal(args[1:])
	case "materialize-acceptance":
		return runMaterializeAcceptance(args[1:])
	case "hash-tree":
		return runHashTree(args[1:])
	case "verify":
		return runVerify(args[1:])
	case "validate-evidence":
		return runValidateEvidence(args[1:])
	case "persist-initial":
		return runPersistInitial(args[1:])
	case "persist-approval":
		return runPersistApproval(args[1:])
	case "persist-step":
		return runPersistStep(args[1:])
	case "persist-evaluation":
		return runPersistEvaluation(args[1:])
	case "watchdog":
		return runWatchdog(args[1:])
	case "list-checks":
		for _, id := range verification.IDs() {
			fmt.Println(id)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runValidate(args []string) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	if err := controller.RequireControllerPaths(*root); err != nil {
		return err
	}
	jsonPaths := []string{
		"schemas/task.schema.json", "schemas/contract.schema.json",
		"schemas/doer-result.schema.json", "schemas/review.schema.json",
		"schemas/evidence.schema.json", "schemas/state.schema.json",
		"models/runtime.lock.json", "models/nemotron.lock.json", "models/qwen.lock.json",
	}
	for _, path := range jsonPaths {
		var raw json.RawMessage
		data, err := os.ReadFile(filepath.Join(*root, path))
		if err != nil {
			return err
		}
		if err := config.Decode(data, &raw); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !json.Valid(raw) {
			return fmt.Errorf("%s is not valid JSON", path)
		}
	}
	if err := filepath.WalkDir(filepath.Join(*root, "workspace"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != "task.json" {
			return nil
		}
		var task contracts.Task
		if err := config.DecodeFile(path, &task); err != nil {
			return err
		}
		return task.Validate()
	}); err != nil {
		return fmt.Errorf("validate workspace task fixtures: %w", err)
	}
	fmt.Printf("validated control plane: %d profiles, %d trusted checks\n", len(assets.Profiles), len(verification.Registry()))
	return nil
}

func runStart(args []string) error {
	flags := flag.NewFlagSet("start", flag.ContinueOnError)
	taskPath := flags.String("task", "", "task JSON")
	output := flags.String("state", "state.json", "output state path")
	jobGUID := flags.String("job-guid", "", "optional UUID override; default derives from task file hash")
	if err := flags.Parse(args); err != nil {
		return err
	}
	taskData, err := os.ReadFile(*taskPath)
	if err != nil {
		return err
	}
	var task contracts.Task
	if err := config.Decode(taskData, &task); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	guid := *jobGUID
	if guid == "" {
		guid = state.TaskGUID(taskData)
	}
	checkpoint, err := state.New(task.TaskID, guid, task.SourceRevision)
	if err != nil {
		return err
	}
	return state.WriteAtomic(*output, checkpoint)
}

func runTaskGUID(args []string) error {
	flags := flag.NewFlagSet("task-guid", flag.ContinueOnError)
	taskPath := flags.String("task", "", "task JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	taskData, err := os.ReadFile(*taskPath)
	if err != nil {
		return err
	}
	var task contracts.Task
	if err := config.Decode(taskData, &task); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, state.TaskGUID(taskData))
	return err
}

func runTaskFromIssue(args []string) error {
	flags := flag.NewFlagSet("task-from-issue", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	eventPath := flags.String("event", os.Getenv("GITHUB_EVENT_PATH"), "GitHub event JSON")
	sourceRevision := flags.String("source-revision", "", "main commit")
	output := flags.String("out", "task.json", "task output")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	event, err := issues.ReadEvent(*eventPath)
	if err != nil {
		return err
	}
	_, data, err := issues.ParseTask(event, *sourceRevision, issues.Limits{
		MaxRequirements:     assets.Limits.MaxTaskRequirements,
		MaxRequirementBytes: assets.Limits.MaxRequirementBytes,
		MaxTaskBytes:        assets.Limits.MaxTaskBytes,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(*output, data, 0o600)
}

func runResolveIssue(args []string) error {
	flags := flag.NewFlagSet("resolve-issue", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	eventPath := flags.String("event", os.Getenv("GITHUB_EVENT_PATH"), "GitHub event JSON")
	workflow := flags.String("workflow", "", "planner or doer")
	output := flags.String("github-output", os.Getenv("GITHUB_OUTPUT"), "GitHub output path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	event, err := issues.ReadEvent(*eventPath)
	if err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	resolution, err := issues.Resolve(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, event, *workflow, assets.Approvals.AuthorizedApprovalRoles)
	if err != nil {
		return err
	}
	if *output == "" {
		_, err = fmt.Fprint(os.Stdout, resolution.Outputs())
		return err
	}
	file, err := os.OpenFile(*output, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteString(resolution.Outputs())
	return err
}

func runTransition(args []string) error {
	flags := flag.NewFlagSet("transition", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	statePath := flags.String("state", "", "state JSON")
	event := flags.String("event", "", "transition event")
	evidenceRef := flags.String("evidence", "", "optional evidence reference")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	checkpoint, err := state.Read(*statePath)
	if err != nil {
		return err
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	if err := checkpoint.Advance(*event, *evidenceRef, limits, time.Now()); err != nil {
		return err
	}
	return state.WriteAtomic(*statePath, checkpoint)
}

func runValidateContract(args []string) error {
	flags := flag.NewFlagSet("validate-contract", flag.ContinueOnError)
	taskPath := flags.String("task", "", "task JSON")
	contractPath := flags.String("contract", "", "contract JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	_, _, err := controller.ValidateContract(*taskPath, *contractPath)
	return err
}

func runInfer(args []string) error {
	flags := flag.NewFlagSet("infer", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	endpoint := flags.String("endpoint", "http://127.0.0.1:8080", "llama-server endpoint")
	role := flags.String("role", "", "profile role")
	promptPath := flags.String("prompt", "", "system prompt")
	inputPath := flags.String("input", "", "untrusted input JSON")
	taskPath := flags.String("task", "", "authoritative task JSON for contract validation (defaults to --input when --kind=contract)")
	contractPath := flags.String("contract", "", "optional approved contract JSON (used to exclude untouched frozen test files when synthesizing workspace edits)")
	schemaPath := flags.String("schema", "", "response schema JSON")
	output := flags.String("out", "", "structured output")
	kind := flags.String("kind", "", "contract, doer-result, or review")
	maxAttempts := flags.Int("max-attempts", 3, "maximum validation-repair inference attempts")
	useMCPTools := flags.Bool("use-mcp-tools", false, "run an MCP coreutils_* tool-calling phase before final structured JSON output")
	mcpTools := flags.String("mcp-tools", "", "optional comma-separated list of coreutils tool names to expose (defaults to a compact per-role subset)")
	workspaceDir := flags.String("workspace-dir", "", "optional local workspace/ directory (executes coreutils_* tools in-process when --use-mcp-tools is set)")
	baseWorkspaceDir := flags.String("base-workspace-dir", "", "optional unmodified baseline workspace/ directory for synthesizing doer edits")
	baseRevision := flags.String("base-revision", "", "candidate revision SHA for synthesized workspace edits")
	if err := flags.Parse(args); err != nil {
		return err
	}
	assets, err := controller.Load(*root)
	if err != nil {
		return err
	}
	profile, ok := assets.Profiles[*role]
	if !ok {
		return fmt.Errorf("unknown role %q", *role)
	}
	prompt, err := os.ReadFile(*promptPath)
	if err != nil {
		return err
	}
	input, err := os.ReadFile(*inputPath)
	if err != nil {
		return err
	}
	schema, err := os.ReadFile(*schemaPath)
	if err != nil {
		return err
	}
	attempts := *maxAttempts
	if attempts < 1 {
		attempts = 1
	}
	if assets.Limits.MaxModelRounds > 0 && attempts > assets.Limits.MaxModelRounds {
		attempts = assets.Limits.MaxModelRounds
	}

	var task contracts.Task
	knownChecks := make(map[string]struct{})
	effectiveSchema := schema
	baseUserContent := string(input)
	if *kind == "contract" {
		effectiveTaskPath := *taskPath
		if effectiveTaskPath == "" {
			effectiveTaskPath = *inputPath
		}
		if err := config.DecodeFile(effectiveTaskPath, &task); err != nil {
			return fmt.Errorf("load authoritative task %s: %w", effectiveTaskPath, err)
		}
		if err := task.Validate(); err != nil {
			return fmt.Errorf("invalid authoritative task: %w", err)
		}
		for _, check := range verification.Registry() {
			knownChecks[check.ID] = struct{}{}
		}
		if specialized, err := specializeContractSchema(schema, task); err == nil {
			effectiveSchema = specialized
		}
		baseUserContent = appendAuthoritativeTaskSummary(baseUserContent, task)
	}

	frozenTestContents := map[string]string{}
	if *contractPath != "" {
		var approved contracts.Contract
		if err := config.DecodeFile(*contractPath, &approved); err != nil {
			return fmt.Errorf("load contract %s: %w", *contractPath, err)
		}
		for _, tf := range approved.TestFiles {
			frozenTestContents[tf.Path] = tf.Content
		}
	}

	client := inference.Client{
		Endpoint:     *endpoint,
		MaxInput:     assets.Limits.MaxInferenceInputBytes,
		MaxOutput:    assets.Limits.MaxInferenceOutputBytes,
		SafetyTokens: 512,
	}

	conversation := []inference.Message{
		{Role: "system", Content: string(prompt)},
		{Role: "user", Content: baseUserContent},
	}
	if *useMCPTools {
		allowedTools := splitList(*mcpTools)
		if len(allowedTools) == 0 {
			allowedTools = defaultRoleMCPTools(*role)
		}
		var localExec inference.ToolExecutor
		if *workspaceDir != "" {
			srv, srvErr := mcpserver.New(*workspaceDir, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
			if srvErr != nil {
				return fmt.Errorf("init in-process coreutils server: %w", srvErr)
			}
			localExec = &localMCPExecutor{server: srv}
		}
		toolMessages, toolCalls, err := client.RunToolLoop(context.Background(), profile, conversation, inference.ToolLoopOptions{
			Prefix:        "coreutils_",
			AllowedTools:  allowedTools,
			MaxRounds:     assets.Limits.MaxModelRounds,
			MaxToolCalls:  assets.Limits.MaxToolCalls,
			LocalExecutor: localExec,
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "gossoon: MCP tool phase completed (%d tool call(s), in-process=%t)\n", toolCalls, localExec != nil)
		conversation = toolMessages
		if toolCalls > 0 || len(conversation) > 2 {
			conversation = append(conversation, inference.Message{
				Role:    "user",
				Content: "Now return only the final JSON object matching the required schema.",
			})
		}
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		var destination any
		switch *kind {
		case "contract":
			destination = &contracts.Contract{}
		case "doer-result":
			destination = &contracts.DoerResult{}
		case "review":
			destination = &contracts.Review{}
		default:
			return fmt.Errorf("unknown result kind %q", *kind)
		}

		attemptMessages := append([]inference.Message(nil), conversation...)
		if attempt > 1 && lastErr != nil {
			feedback := fmt.Sprintf("Previous output failed controller validation (attempt %d/%d):\n%s\nFix every validation error and return one valid JSON object.",
				attempt-1, attempts, lastErr.Error())
			if len(attemptMessages) > 0 && attemptMessages[len(attemptMessages)-1].Role == "user" {
				attemptMessages[len(attemptMessages)-1].Content = attemptMessages[len(attemptMessages)-1].Content + "\n\n" + feedback
			} else {
				attemptMessages = append(attemptMessages, inference.Message{
					Role:    "user",
					Content: feedback,
				})
			}
		}

		result, err := client.CompleteStructuredMessages(context.Background(), profile, attemptMessages, effectiveSchema, destination)
		if err != nil {
			if !errors.Is(err, inference.ErrInvalidModelOutput) {
				return err
			}
			lastErr = err
		} else {
			outputBytes := result.Raw
			switch value := destination.(type) {
			case *contracts.Contract:
				changed := false
				if *workspaceDir != "" && hydrateContractTestsFromWorkspace(value, *workspaceDir) {
					changed = true
				}
				if value.Normalize(task) {
					changed = true
				}
				if changed {
					encoded, marshalErr := json.MarshalIndent(value, "", "  ")
					if marshalErr != nil {
						return marshalErr
					}
					outputBytes = encoded
				}
				lastErr = value.Validate(task, knownChecks)
			case *contracts.DoerResult:
				changed := false
				if *workspaceDir != "" && *baseWorkspaceDir != "" && *baseRevision != "" && len(value.Edits) == 0 && value.Status == "ready_for_verification" {
					synthesized, synthErr := synthesizeWorkspaceEdits(*baseWorkspaceDir, *workspaceDir, *baseRevision, frozenTestContents)
					if synthErr != nil {
						return synthErr
					}
					if len(synthesized) > 0 {
						value.Edits = synthesized
						changed = true
					}
				}
				if value.Normalize() {
					changed = true
				}
				if changed {
					encoded, marshalErr := json.MarshalIndent(value, "", "  ")
					if marshalErr != nil {
						return marshalErr
					}
					outputBytes = encoded
				}
				lastErr = value.Validate()
			case *contracts.Review:
				lastErr = value.Validate()
			}
			if lastErr == nil {
				return os.WriteFile(*output, append(outputBytes, '\n'), 0o600)
			}
		}

		fmt.Fprintf(os.Stderr, "gossoon: infer attempt %d/%d failed validation: %v\n", attempt, attempts, lastErr)
	}
	return fmt.Errorf("inference failed validation after %d attempt(s): %w", attempts, lastErr)
}

func defaultRoleMCPTools(role string) []string {
	switch role {
	case "planner":
		return []string{"ls", "find", "cat", "grep", "mkdir", "write_file"}
	case "executor":
		return []string{"ls", "find", "cat", "grep", "mkdir", "write_file", "rm"}
	default:
		return []string{"ls", "find", "cat", "grep"}
	}
}

type localMCPExecutor struct {
	server *mcpserver.Server
}

func (e *localMCPExecutor) DiscoverTools(_ context.Context, prefix string, allowed []string) ([]any, error) {
	allowedSet := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			allowedSet[trimmed] = true
		}
	}
	listed := e.server.ListTools()
	result := make([]any, 0, len(listed.Tools))
	for _, tool := range listed.Tools {
		exposed := prefix + tool.Name
		if len(allowedSet) > 0 && !allowedSet[tool.Name] && !allowedSet[exposed] {
			continue
		}
		var params map[string]any
		if err := json.Unmarshal(tool.InputSchema, &params); err != nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		result = append(result, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        exposed,
				"description": tool.Description,
				"parameters":  params,
			},
		})
	}
	return result, nil
}

func (e *localMCPExecutor) ExecuteTool(ctx context.Context, name, rawArgs string) (string, error) {
	toolName := strings.TrimPrefix(name, "coreutils_")
	params := json.RawMessage("{}")
	if trimmed := strings.TrimSpace(rawArgs); trimmed != "" && json.Valid([]byte(trimmed)) {
		params = json.RawMessage(trimmed)
	}
	res := e.server.CallTool(ctx, toolName, params)
	return res.Text(), nil
}

func hydrateContractTestsFromWorkspace(contract *contracts.Contract, workspaceDir string) bool {
	changed := false
	for i := range contract.TestFiles {
		tf := &contract.TestFiles[i]
		rel, ok := strings.CutPrefix(tf.Path, "workspace/")
		if !ok || rel == "" {
			continue
		}
		diskPath := filepath.Join(workspaceDir, filepath.FromSlash(rel))
		diskBytes, err := os.ReadFile(diskPath)
		if err != nil || len(bytes.TrimSpace(diskBytes)) == 0 {
			continue
		}
		diskContent := string(diskBytes)
		if strings.HasSuffix(tf.Path, ".go") {
			fset := token.NewFileSet()
			_, jsonErr := parser.ParseFile(fset, tf.Path, tf.Content, 0)
			if jsonErr == nil {
				continue
			}
			fsetDisk := token.NewFileSet()
			if _, diskErr := parser.ParseFile(fsetDisk, tf.Path, diskContent, 0); diskErr == nil {
				tf.Content = diskContent
				changed = true
			}
		} else if strings.TrimSpace(tf.Content) == "" {
			tf.Content = diskContent
			changed = true
		}
	}
	return changed
}

func synthesizeWorkspaceEdits(baseDir, workDir, baseRevision string, frozenTestContents map[string]string) ([]contracts.Edit, error) {
	var relPaths []string
	err := filepath.WalkDir(workDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(workDir, p)
		if err != nil {
			return err
		}
		relPaths = append(relPaths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk workspace %s: %w", workDir, err)
	}
	sort.Strings(relPaths)

	var edits []contracts.Edit
	for _, rel := range relPaths {
		repoPath := "workspace/" + rel
		workBytes, err := os.ReadFile(filepath.Join(workDir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read workspace file %s: %w", rel, err)
		}
		if frozen, ok := frozenTestContents[repoPath]; ok && string(workBytes) == frozen {
			continue
		}
		baseBytes, err := os.ReadFile(filepath.Join(baseDir, filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			edits = append(edits, contracts.Edit{
				FilePath:     repoPath,
				BaseRevision: baseRevision,
				Replacements: []contracts.Replacement{{Old: "", New: string(workBytes)}},
			})
		case err != nil:
			return nil, fmt.Errorf("read base workspace file %s: %w", rel, err)
		case !bytes.Equal(baseBytes, workBytes):
			edits = append(edits, contracts.Edit{
				FilePath:     repoPath,
				BaseRevision: baseRevision,
				Replacements: []contracts.Replacement{{Old: string(baseBytes), New: string(workBytes)}},
			})
		}
	}
	return edits, nil
}

func specializeContractSchema(baseSchema []byte, task contracts.Task) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(baseSchema, &root); err != nil {
		return nil, err
	}
	props, ok := root["properties"].(map[string]any)
	if !ok {
		return baseSchema, nil
	}
	if task.TaskID != "" {
		props["task_id"] = map[string]any{"const": task.TaskID}
	}
	if len(task.Requirements) > 0 {
		reqIDs := make([]string, len(task.Requirements))
		for i := range task.Requirements {
			reqIDs[i] = fmt.Sprintf("R%d", i+1)
		}
		if reqs, ok := props["requirements"].(map[string]any); ok {
			reqs["minItems"] = len(task.Requirements)
			reqs["maxItems"] = len(task.Requirements)
			if items, ok := reqs["items"].(map[string]any); ok {
				if itemProps, ok := items["properties"].(map[string]any); ok {
					itemProps["id"] = map[string]any{"enum": reqIDs}
				}
			}
		}
		if tests, ok := props["acceptance_tests"].(map[string]any); ok {
			if items, ok := tests["items"].(map[string]any); ok {
				if itemProps, ok := items["properties"].(map[string]any); ok {
					if reqIDProp, ok := itemProps["requirement_ids"].(map[string]any); ok {
						reqIDProp["items"] = map[string]any{"enum": reqIDs}
					}
				}
			}
		}
	}
	return json.Marshal(root)
}

func appendAuthoritativeTaskSummary(base string, task contracts.Task) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(base, "\n"))
	b.WriteString("\n\nAuthoritative task contract keys (copy exactly):\n")
	fmt.Fprintf(&b, "- task_id: %q\n", task.TaskID)
	fmt.Fprintf(&b, "- requirement_count: %d\n", len(task.Requirements))
	for i, text := range task.Requirements {
		fmt.Fprintf(&b, "- R%d: %q\n", i+1, text)
	}
	return b.String()
}

func runApplyProposal(args []string) error {
	flags := flag.NewFlagSet("apply-proposal", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	controlRoot := flags.String("control-root", "", "trusted control plane root")
	proposalPath := flags.String("proposal", "", "doer result JSON")
	expectedRevision := flags.String("expected-revision", "", "proposal base revision")
	actualRevision := flags.String("actual-revision", "", "actual candidate revision")
	taskPath := flags.String("task", "", "task JSON")
	contractPath := flags.String("contract", "", "approved contract JSON")
	step := flags.Int("step", 0, "assigned step")
	if err := flags.Parse(args); err != nil {
		return err
	}
	policyRoot := *controlRoot
	if policyRoot == "" {
		policyRoot = *root
	}
	assets, err := controller.Load(policyRoot)
	if err != nil {
		return err
	}

	task, contract, err := controller.ValidateContract(*taskPath, *contractPath)
	if err != nil {
		return err
	}
	var proposal contracts.DoerResult
	if err := config.DecodeFile(*proposalPath, &proposal); err != nil {
		return err
	}
	if err := proposal.Validate(); err != nil {
		return err
	}
	if proposal.Status != "ready_for_verification" {
		return fmt.Errorf("proposal status %q is not editable", proposal.Status)
	}
	if *step < 1 || *step > len(contract.Steps) {
		return fmt.Errorf("invalid step %d", *step)
	}
	assigned := contract.Steps[*step-1]
	allowed := make(map[string]bool)
	for _, path := range assigned.EditablePaths {
		allowed[path] = true
	}
	for _, checkID := range proposal.CheckIDs {
		found := false
		for _, allowedCheck := range assigned.CheckIDs {
			if checkID == allowedCheck {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("proposal requests check %q outside assigned step", checkID)
		}
	}
	toolbox := tools.Toolbox{Root: *root, Policy: assets.Tools, Protected: assets.Protected}
	_ = task
	frozenTests := make(map[string]bool, len(contract.TestFiles))
	for _, test := range contract.TestFiles {
		frozenTests[test.Path] = true
	}
	for _, edit := range proposal.Edits {
		if frozenTests[edit.FilePath] {
			return fmt.Errorf("proposal attempts to edit frozen acceptance test %q", edit.FilePath)
		}
		pathAllowed := false
		for path := range allowed {
			if edit.FilePath == path || strings.HasPrefix(edit.FilePath, strings.TrimSuffix(path, "/")+"/") {
				pathAllowed = true
				break
			}
		}
		if !pathAllowed {
			return fmt.Errorf("proposal edit %q is outside assigned step paths", edit.FilePath)
		}
		if err := toolbox.ApplyEdit(edit, *expectedRevision, *actualRevision); err != nil {
			return err
		}
	}
	return nil
}

func runHashTree(args []string) error {
	flags := flag.NewFlagSet("hash-tree", flag.ContinueOnError)
	root := flags.String("root", ".", "candidate root")
	if err := flags.Parse(args); err != nil {
		return err
	}

	hash, err := evidence.HashTree(*root)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, hash)
	return err
}

func runMaterializeAcceptance(args []string) error {
	flags := flag.NewFlagSet("materialize-acceptance", flag.ContinueOnError)
	contractPath := flags.String("contract", "", "frozen contract JSON")
	root := flags.String("root", ".", "disposable candidate root")
	throughStep := flags.Int("through-step", 0, "activate tests through this step; zero means all baseline tests")
	if err := flags.Parse(args); err != nil {
		return err
	}
	return controller.MaterializeAcceptance(*contractPath, *root, *throughStep)
}

func runVerify(args []string) error {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root")
	checks := flags.String("checks", "", "comma-separated trusted checks")
	candidateSHA := flags.String("candidate-sha", "", "candidate revision")
	contractPath := flags.String("contract", "", "contract JSON")
	taskID := flags.String("task-id", "", "task ID")
	step := flags.Int("step", 0, "step")
	output := flags.String("out", "evidence.json", "evidence output")
	timeout := flags.Duration("timeout", 10*time.Minute, "per-check timeout")
	maxOutput := flags.Int("max-output", 1<<20, "output byte limit")
	logDir := flags.String("log-dir", "", "bounded check log output directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	contractHash, err := evidence.HashFile(*contractPath)
	if err != nil {
		return err
	}
	checkIDs := splitList(*checks)
	if *logDir == "" {
		*logDir = filepath.Join(filepath.Dir(*output), "logs")
	}
	report, err := verification.Run(context.Background(), *root, *taskID, *step, *candidateSHA, contractHash, checkIDs, *maxOutput, *timeout, *logDir)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*output, append(data, '\n'), 0o600)
}

func runValidateEvidence(args []string) error {
	flags := flag.NewFlagSet("validate-evidence", flag.ContinueOnError)
	evidencePath := flags.String("evidence", "", "evidence JSON")
	contractPath := flags.String("contract", "", "contract JSON")
	candidateSHA := flags.String("candidate-sha", "", "candidate revision")
	checks := flags.String("checks", "", "comma-separated checks")
	reviewApproved := flags.Bool("review-approved", false, "review approval")
	protectedUnchanged := flags.Bool("protected-unchanged", false, "protected paths unchanged")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var report evidence.Report
	if err := config.DecodeFile(*evidencePath, &report); err != nil {
		return err
	}
	contractHash, err := evidence.HashFile(*contractPath)
	if err != nil {
		return err
	}
	return controller.AcceptEvidence(report, *candidateSHA, contractHash, splitList(*checks), *reviewApproved, *protectedUnchanged)
}

func runPersistInitial(args []string) error {
	flags := flag.NewFlagSet("persist-initial", flag.ContinueOnError)
	root := flags.String("root", ".", "trusted control root")
	taskPath := flags.String("task", "", "task JSON")
	originalTaskPath := flags.String("task-source", "", "original task JSON used for job GUID")
	contractPath := flags.String("contract", "", "contract JSON")
	reviewPath := flags.String("review", "", "contract review JSON")
	evidencePath := flags.String("evidence", "", "baseline evidence JSON")
	sourceSHA := flags.String("source-sha", "", "main source SHA")
	jobGUID := flags.String("job-guid", "", "job GUID")
	runtimeDigest := flags.String("runtime-digest", "", "runtime image digest")
	modelDigest := flags.String("model-digest", "", "model image digest")
	doerModelDigest := flags.String("doer-model-digest", "", "executor model image digest")
	controllerDigest := flags.String("controller-digest", "", "controller image digest")
	issueNumber := flags.Int("issue-number", 0, "source issue number")
	runURL := flags.String("run-url", "", "workflow run URL")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	sha, err := controller.PersistInitial(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, controller.PersistInitialOptions{
		Root: *root, TaskPath: *taskPath, OriginalTaskPath: *originalTaskPath, ContractPath: *contractPath,
		ReviewPath: *reviewPath, EvidencePath: *evidencePath,
		SourceSHA: *sourceSHA, JobGUID: *jobGUID,
		RuntimeDigest: *runtimeDigest, ModelDigest: *modelDigest,
		DoerModelDigest: *doerModelDigest, ControllerDigest: *controllerDigest,
		Repository: os.Getenv("GITHUB_REPOSITORY"), IssueNumber: *issueNumber, RunURL: *runURL,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
}

func runPersistApproval(args []string) error {
	flags := flag.NewFlagSet("persist-approval", flag.ContinueOnError)
	root := flags.String("root", ".", "trusted control root")
	jobGUID := flags.String("job-guid", "", "job GUID")
	expectedSHA := flags.String("expected-state-sha", "", "state ref SHA")
	runURL := flags.String("run-url", "", "workflow run URL")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	sha, err := controller.PersistApproval(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, controller.PersistApprovalOptions{
		JobGUID: *jobGUID, ExpectedStateSHA: *expectedSHA, ControlRoot: *root,
		Actor: os.Getenv("GITHUB_ACTOR"), RunURL: *runURL,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
}

func runPersistStep(args []string) error {
	flags := flag.NewFlagSet("persist-step", flag.ContinueOnError)
	controlRoot := flags.String("control-root", ".", "trusted control root")
	candidateRoot := flags.String("candidate-root", "", "applied candidate checkout")
	jobGUID := flags.String("job-guid", "", "job GUID")
	expectedSHA := flags.String("expected-state-sha", "", "state ref SHA")
	proposalPath := flags.String("proposal", "", "doer result JSON")
	evidencePath := flags.String("evidence", "", "verification evidence JSON")
	runURL := flags.String("run-url", "", "workflow run URL")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	sha, err := controller.PersistStep(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, controller.PersistStepOptions{
		ControlRoot: *controlRoot, CandidateRoot: *candidateRoot,
		JobGUID: *jobGUID, ExpectedStateSHA: *expectedSHA,
		ProposalPath: *proposalPath, EvidencePath: *evidencePath,
		RunURL: *runURL,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
}

func runPersistEvaluation(args []string) error {
	flags := flag.NewFlagSet("persist-evaluation", flag.ContinueOnError)
	controlRoot := flags.String("control-root", ".", "trusted control root")
	candidateRoot := flags.String("candidate-root", "", "candidate checkout")
	jobGUID := flags.String("job-guid", "", "job GUID")
	expectedSHA := flags.String("expected-state-sha", "", "state ref SHA")
	reviewPath := flags.String("review", "", "implementation review JSON")
	evidencePath := flags.String("evidence", "", "verification evidence JSON")
	runURL := flags.String("run-url", "", "workflow run URL")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	sha, err := controller.PersistEvaluation(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, controller.PersistEvaluationOptions{
		ControlRoot: *controlRoot, CandidateRoot: *candidateRoot,
		JobGUID: *jobGUID, ExpectedStateSHA: *expectedSHA,
		ReviewPath: *reviewPath, EvidencePath: *evidencePath,
		RunURL: *runURL,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
}

func runWatchdog(args []string) error {
	flags := flag.NewFlagSet("watchdog", flag.ContinueOnError)
	staleAfter := flags.Duration("stale-after", 20*time.Minute, "handoff staleness duration")
	maxDispatches := flags.Int("max-dispatches", 3, "maximum handoff dispatch attempts")
	runURL := flags.String("run-url", "", "workflow run URL")
	apply := flags.Bool("apply", false, "persist retries and dispatch; default is dry-run")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	client := gh.Client{Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN")}
	results, err := client.ReconcileWatchdog(context.Background(), gh.WatchdogOptions{
		StaleAfter: *staleAfter, MaxDispatches: *maxDispatches, Apply: *apply, RunURL: *runURL,
	}, time.Now())
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(results)
}

func githubRepository() (string, string, error) {
	parts := strings.Split(os.Getenv("GITHUB_REPOSITORY"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("GITHUB_REPOSITORY must be owner/repository")
	}
	return parts[0], parts[1], nil
}

func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" {
			result = append(result, item)
		}
	}
	return result
}
