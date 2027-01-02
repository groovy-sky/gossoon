package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/controller"
	"github.com/groovy-sky/gossoon/internal/evidence"
	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/goquality"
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
		return errors.New("usage: gossoon <validate|start|plan|work|eval|task-guid|task-from-issue|resolve-issue|transition|validate-contract|apply-proposal|materialize-acceptance|hash-tree|verify|validate-evidence|persist-initial|persist-work|list-checks>")
	}
	switch args[0] {
	case "validate":
		return runValidate(args[1:])
	case "start":
		return runStart(args[1:])
	case "plan":
		return runPlan(args[1:])
	case "work":
		return runWork(args[1:])
	case "eval":
		return runEval(args[1:])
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
	case "persist-work":
		return runPersistWork(args[1:])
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
		"schemas/doer-result.schema.json", "schemas/plan-draft.schema.json",
		"schemas/step-test-result.schema.json", "schemas/work-result.schema.json",
		"schemas/evidence.schema.json", "schemas/state.schema.json",
		"models/runtime.lock.json", "models/qwen.lock.json", "models/nemotron.lock.json",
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
	workflow := flags.String("workflow", "", "agent")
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

type cachedTestRun struct {
	mutationSeq int
	passed      bool
	output      string
	truncated   bool
}

type localMCPExecutor struct {
	server              *mcpserver.Server
	workspaceDir        string
	candidateRoot       string
	verifierImage       string
	goCacheDir          string
	checkTimeout        time.Duration
	allowedWriteDirs    []string
	frozenPaths         map[string]bool
	suggestedFile       string
	requireGoTest       bool
	autoOverwrite       bool
	mutationSeq         int
	repairs             int
	lastTestRuns        map[string]cachedTestRun
	lastRejectErr       error
	lastRejectedPath    string
	lastRejectedContent string
	// stubFiles maps untouched scaffold stubs (workspace-relative) to their content.
	stubFiles map[string]string
	// earlierFiles maps files built by previous steps to their content at step start.
	earlierFiles map[string]string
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
			return nil, fmt.Errorf("decode schema for coreutils_%s: %w", tool.Name, err)
		}
		if tool.Name == "write_file" && e.requireGoTest && e.suggestedFile != "" {
			if props, ok := params["properties"].(map[string]any); ok {
				if pathSchema, ok := props["path"].(map[string]any); ok {
					pathSchema["enum"] = []string{e.suggestedFile}
					pathSchema["description"] = fmt.Sprintf("Must be %q (the assigned Go acceptance test file).", e.suggestedFile)
				}
			}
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
	if e.verifierImage != "" && e.candidateRoot != "" {
		result = append(result, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        prefix + "go_test_func",
				"description": "Run Go tests inside the networkless verifier container. Passing a *_StepNN contract test name or omitting test_name runs all tests in the package.",
				"parameters": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"package"},
					"properties": map[string]any{
						"package": map[string]any{
							"type":        "string",
							"description": "Workspace-relative Go package directory (for example \"tetris/game\").",
							"maxLength":   512,
						},
						"test_name": map[string]any{
							"type":        "string",
							"description": "Optional Go test function name matching ^Test[A-Za-z0-9_]+$. Omit or pass a *_StepNN test name to run all tests in the package.",
							"maxLength":   128,
						},
					},
				},
			},
		})
	}
	return result, nil
}

func (e *localMCPExecutor) ExecuteTool(ctx context.Context, name, rawArgs string) (string, error) {
	toolName := strings.TrimPrefix(name, "coreutils_")
	params := json.RawMessage("{}")
	if trimmed := strings.TrimSpace(rawArgs); trimmed != "" && !json.Valid([]byte(trimmed)) {
		return "", fmt.Errorf("invalid arguments for %s", name)
	} else if trimmed != "" {
		params = json.RawMessage(trimmed)
	}
	if toolName == "go_test_func" {
		return e.executeGoTestFunc(ctx, params)
	}
	restoreStubs := func() {}
	prunedStubs := false
	preRepairs := 0
	if toolName == "write_file" {
		before := params
		params = e.keepEarlierDecls(params)
		if !bytes.Equal(before, params) {
			preRepairs++
		}
		restoreStubs, prunedStubs = e.dropStubMethods(params)
		if prunedStubs {
			preRepairs++
		}
	}
	normalizedParams, loggedPath, normRepairs, scopeErr := normalizeMCPToolParamsWithRepairs(
		toolName, params, e.workspaceDir, e.allowedWriteDirs, e.frozenPaths, e.suggestedFile, e.requireGoTest, e.autoOverwrite,
	)
	// Pruning a stub is a change even when the written file stays the same.
	if scopeErr == nil && toolName == "write_file" && !prunedStubs {
		scopeErr = e.rejectUnchangedWrite(normalizedParams)
	}
	if scopeErr != nil {
		restoreStubs()
		e.lastRejectErr = scopeErr
		e.lastRejectedPath = loggedPath
		if toolName == "write_file" {
			var parsed map[string]any
			if err := json.Unmarshal(params, &parsed); err == nil {
				if content, ok := parsed["content"].(string); ok {
					e.lastRejectedContent = content
				}
			}
		}
		fmt.Fprintf(os.Stderr, "gossoon: tool %s path=%q rejected=%s\n", toolName, loggedPath, scopeErr.Error())
		return "", scopeErr
	}
	res := e.server.CallTool(ctx, toolName, normalizedParams)
	if res.IsError {
		restoreStubs()
		fmt.Fprintf(os.Stderr, "gossoon: tool %s path=%q error=%s\n", toolName, loggedPath, strings.TrimSpace(res.Text()))
	} else {
		e.repairs += preRepairs + normRepairs
		switch toolName {
		case "write_file", "edit_file", "mv", "cp", "rm", "touch", "mkdir", "go_cleanup":
			e.mutationSeq++
		}
		if toolName == "edit_file" && !e.requireGoTest && strings.HasSuffix(loggedPath, ".go") && e.workspaceDir != "" {
			e.autoCleanGoFile(loggedPath)
		}
		fmt.Fprintf(os.Stderr, "gossoon: tool %s path=%q ok\n", toolName, loggedPath)
	}
	return res.Text(), nil
}

func (e *localMCPExecutor) autoCleanGoFile(relPath string) {
	clean := filepath.ToSlash(filepath.Clean(relPath))
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") || e.frozenPaths[clean] {
		return
	}
	absPath := filepath.Join(e.workspaceDir, filepath.FromSlash(clean))
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return
	}
	cleaned, err := goquality.CleanupSource(clean, string(data))
	if err != nil || !cleaned.Changed {
		return
	}
	_ = os.WriteFile(absPath, []byte(cleaned.Content), info.Mode().Perm())
}

// keepEarlierDecls adds back exported declarations and tests from previous steps
// that a whole-file write left out.
func (e *localMCPExecutor) keepEarlierDecls(params json.RawMessage) json.RawMessage {
	var args map[string]any
	if json.Unmarshal(params, &args) != nil {
		return params
	}
	rawPath, _ := args["path"].(string)
	content, _ := args["content"].(string)
	target := path.Clean(stripWorkspacePrefix(strings.TrimSpace(rawPath)))
	original, ok := e.earlierFiles[target]
	if !ok {
		return params
	}
	if repaired, ok := goquality.RepairMissingParens(content); ok {
		content = repaired
	}
	// A declaration moved to a sibling file is not lost.
	var elsewhere []string
	dir := filepath.Join(e.workspaceDir, filepath.FromSlash(path.Dir(target)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return params
	}
	for _, entry := range entries {
		if entry.Name() == path.Base(target) || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		if data, err := os.ReadFile(filepath.Join(dir, entry.Name())); err == nil {
			elsewhere = append(elsewhere, goquality.DeclNames(string(data))...)
		}
	}
	merged, restored := goquality.RestoreDroppedDecls(original, content, elsewhere)
	if len(restored) == 0 {
		return params
	}
	args["content"] = merged
	encoded, err := json.Marshal(args)
	if err != nil {
		return params
	}
	fmt.Fprintf(os.Stderr, "gossoon: kept %s from earlier steps in %q\n", strings.Join(restored, ", "), target)
	return encoded
}

// rejectUnchangedWrite reports a write that would leave the file as it is.
// Reporting success let the model repeat one file until its attempts ran out.
func (e *localMCPExecutor) rejectUnchangedWrite(params json.RawMessage) error {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Append  bool   `json:"append"`
	}
	if e.requireGoTest || e.workspaceDir == "" || json.Unmarshal(params, &args) != nil || args.Append {
		return nil
	}
	target := path.Clean(stripWorkspacePrefix(strings.TrimSpace(args.Path)))
	if !filepath.IsLocal(target) {
		return nil
	}
	current, err := os.ReadFile(filepath.Join(e.workspaceDir, filepath.FromSlash(target)))
	if err != nil || string(current) != args.Content {
		return nil
	}
	return fmt.Errorf("write_file changed nothing: the content is identical to the current %q. "+
		"Writing it again cannot fix a failing check; change the code that causes the failure", target)
}

// dropStubMethods removes from untouched scaffold stubs the methods that a write
// to another file in the same package declares, so the model's version replaces
// the placeholder. It reports whether it changed a stub, and returns a function
// that undoes this if the write is rejected.
func (e *localMCPExecutor) dropStubMethods(params json.RawMessage) (func(), bool) {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if json.Unmarshal(params, &args) != nil || e.workspaceDir == "" {
		return func() {}, false
	}
	target := path.Clean(stripWorkspacePrefix(strings.TrimSpace(args.Path)))
	if !strings.HasSuffix(target, ".go") || strings.HasSuffix(target, "_test.go") {
		return func() {}, false
	}
	if repaired, ok := goquality.RepairMissingParens(args.Content); ok {
		args.Content = repaired
	}
	previous := map[string]string{}
	for stub, original := range e.stubFiles {
		if stub == target || path.Dir(stub) != path.Dir(target) {
			continue
		}
		full := filepath.Join(e.workspaceDir, filepath.FromSlash(stub))
		// A stub the model has edited is its own work now.
		if data, err := os.ReadFile(full); err != nil || string(data) != original {
			continue
		}
		pruned, ok := goquality.DropRedeclaredMethods(stub, original, args.Content)
		if !ok || os.WriteFile(full, []byte(pruned), 0o600) != nil {
			continue
		}
		previous[stub] = original
		e.stubFiles[stub] = pruned
		fmt.Fprintf(os.Stderr, "gossoon: removed stub method(s) from %q redeclared by %q\n", stub, target)
	}
	return func() {
		for stub, original := range previous {
			if err := os.WriteFile(filepath.Join(e.workspaceDir, filepath.FromSlash(stub)), []byte(original), 0o600); err != nil {
				fmt.Fprintf(os.Stderr, "gossoon: restore stub %q: %v\n", stub, err)
				continue
			}
			e.stubFiles[stub] = original
		}
	}, len(previous) > 0
}

func normalizeMCPToolParams(
	toolName string, raw json.RawMessage, workspaceDir string,
	allowedWriteDirs []string, frozenPaths map[string]bool,
	suggestedFile string, requireGoTest, autoOverwrite bool,
) (json.RawMessage, string, error) {
	encoded, loggedPath, _, err := normalizeMCPToolParamsWithRepairs(
		toolName, raw, workspaceDir, allowedWriteDirs, frozenPaths, suggestedFile, requireGoTest, autoOverwrite,
	)
	return encoded, loggedPath, err
}

func normalizeMCPToolParamsWithRepairs(
	toolName string, raw json.RawMessage, workspaceDir string,
	allowedWriteDirs []string, frozenPaths map[string]bool,
	suggestedFile string, requireGoTest, autoOverwrite bool,
) (json.RawMessage, string, int, error) {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return raw, "", 0, nil
	}
	changed := false
	repairs := 0
	loggedPath := ""
	for _, key := range []string{"path", "source", "destination"} {
		val, ok := args[key].(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(val)
		rewritten := stripWorkspacePrefix(trimmed)
		if rewritten != val {
			args[key] = rewritten
			changed = true
		}
		if key == "path" || loggedPath == "" {
			loggedPath = rewritten
		}
	}
	checkMutatingPath := func(target string, checkFrozen bool) error {
		if target == "" {
			return nil
		}
		clean := filepath.ToSlash(filepath.Clean(target))
		if len(allowedWriteDirs) > 0 && !isPathWithinAllowedDirs(clean, allowedWriteDirs) {
			hint := ""
			if suggestedFile != "" {
				hint = fmt.Sprintf(" (for example %q)", suggestedFile)
			}
			return fmt.Errorf("%s path %q must be inside %s%s", toolName, target, formatAllowedDirs(allowedWriteDirs), hint)
		}
		if checkFrozen && frozenPaths[clean] {
			alt := suggestedUnitTestPath(clean)
			return fmt.Errorf("%s path %q is a frozen acceptance test and cannot be modified; leave it untouched and write your unit tests in a separate *_test.go file in the same directory (for example %q)", toolName, target, alt)
		}
		return nil
	}
	switch toolName {
	case "mkdir":
		if target, ok := args["path"].(string); ok {
			if err := checkMutatingPath(target, false); err != nil {
				return raw, loggedPath, 0, err
			}
			if looksLikeFilePath(target) {
				return raw, loggedPath, 0, fmt.Errorf("mkdir path %q looks like a file path, not a directory; use coreutils_write_file to create files (parent directories are created automatically)", target)
			}
		}
	case "touch", "rm", "edit_file", "go_cleanup":
		if target, ok := args["path"].(string); ok {
			if err := checkMutatingPath(target, true); err != nil {
				return raw, loggedPath, 0, err
			}
		}
	case "cp":
		if target, ok := args["destination"].(string); ok {
			if err := checkMutatingPath(target, true); err != nil {
				return raw, loggedPath, 0, err
			}
		}
	case "mv":
		for _, key := range []string{"source", "destination"} {
			if target, ok := args[key].(string); ok {
				if err := checkMutatingPath(target, true); err != nil {
					return raw, loggedPath, 0, err
				}
			}
		}
	case "write_file":
		if requireGoTest && suggestedFile != "" {
			if rawTarget, _ := args["path"].(string); strings.TrimSpace(rawTarget) == "" {
				args["path"] = suggestedFile
				loggedPath = suggestedFile
				changed = true
			}
		}
		if target, ok := args["path"].(string); ok && target != "" {
			if err := checkMutatingPath(target, true); err != nil {
				return raw, loggedPath, 0, err
			}
			clean := filepath.ToSlash(filepath.Clean(target))
			if requireGoTest {
				if !strings.HasSuffix(clean, "_test.go") {
					hint := ""
					if suggestedFile != "" {
						hint = fmt.Sprintf("; write the Go acceptance test to %q instead (for documentation or non-code steps, read and verify the target file with os.ReadFile)", suggestedFile)
					}
					return raw, loggedPath, 0, fmt.Errorf("planner test path %q must end with _test.go%s", target, hint)
				}
				content, _ := args["content"].(string)
				if cleaned, cleanErr := goquality.CleanupSource(clean, content); cleanErr == nil && cleaned.Changed {
					content = cleaned.Content
					args["content"] = content
					changed = true
					repairs++
				} else if normalized, ok := contracts.NormalizeGoTestImports(clean, content); ok {
					content = normalized
					args["content"] = content
					changed = true
					repairs++
				}
				if normalizedPaths, ok := contracts.NormalizeGoTestPaths(clean, content); ok {
					content = normalizedPaths
					args["content"] = content
					changed = true
					repairs++
				}
				if err := contracts.ValidateGoTest(clean, content); err != nil {
					return raw, loggedPath, 0, formatGoTestRejection(target, err)
				}
			} else if strings.HasSuffix(clean, ".go") {
				if strings.HasSuffix(clean, "_test.go") {
					parentDir := path.Base(path.Dir(clean))
					if parentDir == "test" || parentDir == "tests" {
						pkgParent := path.Dir(path.Dir(clean))
						suggested := path.Join(pkgParent, path.Base(clean))
						return raw, loggedPath, 0, fmt.Errorf("Go test file %q must live directly in the package directory (not in a %q subdirectory); write it to %q instead", target, parentDir, suggested)
					}
				}
				content, _ := args["content"].(string)
				if repaired, ok := goquality.RepairMissingParens(content); ok {
					content = repaired
					args["content"] = content
					changed = true
					repairs++
				}
				fset := token.NewFileSet()
				parsedFile, parseErr := parser.ParseFile(fset, clean, content, parser.ParseComments)
				if parseErr != nil {
					return raw, loggedPath, 0, fmt.Errorf("invalid Go source in %q: %w", target, parseErr)
				}
				if !strings.HasSuffix(clean, "_test.go") {
					for _, imp := range parsedFile.Imports {
						if strings.Trim(imp.Path.Value, `"`) == "testing" {
							suggested := strings.TrimSuffix(clean, ".go") + "_test.go"
							return raw, loggedPath, 0, fmt.Errorf("non-test Go file %q imports \"testing\"; unit tests must live in a *_test.go file (for example %q)", target, suggested)
						}
					}
				}
				pkgDir := ""
				if workspaceDir != "" {
					pkgDir = filepath.Join(workspaceDir, filepath.Dir(filepath.FromSlash(clean)))
				}
				if pkgErr := goquality.CheckDirPackage(clean, parsedFile.Name.Name, pkgDir); pkgErr != nil {
					return raw, loggedPath, 0, pkgErr
				}
				if strings.HasSuffix(clean, "_test.go") {
					if stripped, dropped := goquality.StripDuplicateTestFuncs(clean, content, pkgDir); len(dropped) > 0 {
						content = stripped
						args["content"] = content
						changed = true
						repairs++
					}
				}
				if dupErr := goquality.CheckPackageDuplicateDecls(clean, content, pkgDir); dupErr != nil {
					return raw, loggedPath, 0, fmt.Errorf("duplicate Go declaration in %q: %w", target, dupErr)
				}
				if cleaned, cleanErr := goquality.CleanupSource(clean, content); cleanErr == nil && cleaned.Changed {
					content = cleaned.Content
					args["content"] = content
					changed = true
					repairs++
				} else if formatted, fmtErr := format.Source([]byte(content)); fmtErr == nil && string(formatted) != content {
					content = string(formatted)
					args["content"] = content
					changed = true
				}
				if workspaceDir != "" && filepath.IsLocal(clean) {
					if imported, ok := goquality.AddLocalImports(workspaceDir, clean, contracts.WorkspaceImportPrefix, content); ok {
						args["content"] = imported
						changed = true
						repairs++
					}
				}
			}
			if autoOverwrite {
				if _, hasOverwrite := args["overwrite"]; !hasOverwrite {
					if _, hasAppend := args["append"]; !hasAppend {
						args["overwrite"] = true
						changed = true
					}
				}
			}
			if workspaceDir != "" && !strings.HasPrefix(clean, "/") && clean != ".." && !strings.HasPrefix(clean, "../") {
				parent := filepath.ToSlash(filepath.Dir(clean))
				if parent != "." && parent != "" {
					_ = ensureWorkspaceDir(workspaceDir, "workspace/"+parent)
				}
				if autoOverwrite {
					absTarget := filepath.Join(workspaceDir, filepath.FromSlash(clean))
					if info, statErr := os.Lstat(absTarget); statErr == nil && info.IsDir() {
						if entries, readErr := os.ReadDir(absTarget); readErr == nil && len(entries) == 0 {
							_ = os.Remove(absTarget)
						}
					}
				}
			}
		}
	}
	if !changed {
		return raw, loggedPath, repairs, nil
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return raw, loggedPath, repairs, nil
	}
	return encoded, loggedPath, repairs, nil
}

func suggestedUnitTestPath(frozenCleanPath string) string {
	dir := path.Dir(frozenCleanPath)
	if dir == "." || dir == "" || dir == "/" {
		return "unit_test.go"
	}
	pkg := inferGoPackageName("workspace/" + dir)
	if pkg == "" {
		pkg = "unit"
	}
	return path.Join(dir, pkg+"_test.go")
}

func formatGoTestRejection(target string, err error) error {
	if hint := goTestRejectionHint(err); hint != "" {
		return fmt.Errorf("invalid Go test in %q: %w; %s", target, err, hint)
	}
	return fmt.Errorf("invalid Go test in %q: %w", target, err)
}

func goTestRejectionHint(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "raw string literal not terminated"):
		return "close every backtick raw string literal `...` and never nest backticks inside it; use double-quoted \"...\" strings instead"
	case strings.Contains(msg, "string literal not terminated"):
		return "Go double-quoted \"...\" strings cannot span multiple lines (in JSON tool arguments, \\n becomes a raw newline); use a backtick raw string `...` or strings.Join([]string{...}, \"\\n\") for multi-line text, or write \\\\n in JSON for a single-line escape"
	case strings.Contains(msg, "contains no runnable Go test"):
		return "include at least one non-empty func Test...(t *testing.T) with real Go assertions (not empty or comments-only stubs)"
	case strings.Contains(msg, "contains ignore build tag"):
		return "remove any // +build ignore or //go:build ignore directive"
	case strings.Contains(msg, "declared and not used"):
		return "remove unused local variables, replace them with \"_\" (for example `_, err := os.Stat(...)`), or assert on them"
	case strings.Contains(msg, "expected '(', found"):
		return "Go does not allow named nested functions inside a function body; move helper functions to package top level or use an anonymous closure (e.g. `helper := func(...) { ... }`)"
	default:
		return ""
	}
}

var fileLikeExtensions = map[string]bool{
	".go": true, ".md": true, ".txt": true, ".json": true,
	".yaml": true, ".yml": true, ".toml": true, ".sh": true,
	".mod": true, ".sum": true, ".xml": true, ".html": true,
	".css": true, ".js": true, ".ts": true, ".py": true,
	".sql": true, ".csv": true, ".ini": true, ".cfg": true,
	".conf": true, ".env": true, ".lock": true,
}

func looksLikeFilePath(target string) bool {
	base := filepath.Base(filepath.ToSlash(filepath.Clean(target)))
	if base == "" || base == "." || base == "/" || strings.HasPrefix(base, ".") {
		return false
	}
	return fileLikeExtensions[strings.ToLower(filepath.Ext(base))]
}

var validGoTestFuncName = regexp.MustCompile(`^Test[A-Za-z0-9_]+$`)

var stepContractTestNameRe = regexp.MustCompile(`_Step\d+$`)

func buildGoTestFuncDockerArgs(uid, candidateRoot, verifierImage, pkgRel, testName string, goCacheDir ...string) ([]string, error) {
	cleanPkg := filepath.ToSlash(filepath.Clean(stripWorkspacePrefix(strings.TrimSpace(pkgRel))))
	if cleanPkg == "" || cleanPkg == ".." || strings.HasPrefix(cleanPkg, "../") || strings.HasPrefix(cleanPkg, "/") {
		return nil, fmt.Errorf("invalid package path %q", pkgRel)
	}
	trimmedTest := strings.TrimSpace(testName)
	if trimmedTest != "" && !validGoTestFuncName.MatchString(trimmedTest) {
		return nil, fmt.Errorf("test_name %q must match %s", testName, validGoTestFuncName.String())
	}
	absCandidate, err := filepath.Abs(candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve candidate root %q: %w", candidateRoot, err)
	}
	pkgArg := "./workspace"
	if cleanPkg != "." {
		pkgArg = "./workspace/" + cleanPkg
	}
	args := []string{
		"run", "--rm",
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
		"--volume", absCandidate + ":/src:ro",
	}
	if len(goCacheDir) > 0 && strings.TrimSpace(goCacheDir[0]) != "" {
		absCache, err := filepath.Abs(goCacheDir[0])
		if err != nil {
			return nil, fmt.Errorf("resolve go cache dir %q: %w", goCacheDir[0], err)
		}
		args = append(args, "--volume", absCache+":/tmp/go-cache:rw")
	}
	args = append(args,
		"--workdir", "/src",
		"--entrypoint", "go",
		verifierImage,
		"test", "-v", "-count=1",
	)
	if trimmedTest != "" && !stepContractTestNameRe.MatchString(trimmedTest) {
		args = append(args, "-run", "^"+trimmedTest+"$")
	}
	args = append(args, pkgArg)
	return args, nil
}

func (e *localMCPExecutor) executeGoTestFunc(ctx context.Context, raw json.RawMessage) (string, error) {
	if e.verifierImage == "" || e.candidateRoot == "" {
		return "", fmt.Errorf("go_test_func is unavailable in this session")
	}
	var args struct {
		Package  string `json:"package"`
		TestName string `json:"test_name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid go_test_func arguments: %w", err)
	}
	uid := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	dockerArgs, err := buildGoTestFuncDockerArgs(uid, e.candidateRoot, e.verifierImage, args.Package, args.TestName, e.goCacheDir)
	if err != nil {
		return "", err
	}
	cacheTestKey := strings.TrimSpace(args.TestName)
	if cacheTestKey == "" || stepContractTestNameRe.MatchString(cacheTestKey) {
		cacheTestKey = "*"
	}
	cacheKey := filepath.ToSlash(filepath.Clean(stripWorkspacePrefix(strings.TrimSpace(args.Package)))) + "::" + cacheTestKey
	if prev, ok := e.lastTestRuns[cacheKey]; ok && prev.mutationSeq == e.mutationSeq {
		note := "same failure (no workspace files changed since last run); edit the implementation before re-running"
		if prev.passed {
			note = "already passed with no workspace changes; stop calling tools now"
		}
		fmt.Fprintf(os.Stderr, "gossoon: tool go_test_func pkg=%q test=%q passed=%t (cached)\n", args.Package, args.TestName, prev.passed)
		resp, _ := json.Marshal(map[string]any{
			"success":   prev.passed,
			"cached":    true,
			"note":      note,
			"package":   args.Package,
			"test_name": args.TestName,
			"truncated": prev.truncated,
			"output":    prev.output,
		})
		return string(resp), nil
	}
	timeout := e.checkTimeout
	if timeout <= 0 || timeout > 60*time.Second {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "docker", dockerArgs...)
	combined, runErr := cmd.CombinedOutput()
	outStr := string(combined)
	truncated := false
	if len(outStr) > maxFeedbackBytes {
		outStr = outStr[len(outStr)-maxFeedbackBytes:]
		truncated = true
	}
	passed := runErr == nil
	if e.lastTestRuns == nil {
		e.lastTestRuns = make(map[string]cachedTestRun)
	}
	e.lastTestRuns[cacheKey] = cachedTestRun{
		mutationSeq: e.mutationSeq,
		passed:      passed,
		output:      outStr,
		truncated:   truncated,
	}
	fmt.Fprintf(os.Stderr, "gossoon: tool go_test_func pkg=%q test=%q passed=%t\n", args.Package, args.TestName, passed)
	resp, _ := json.Marshal(map[string]any{
		"success":   passed,
		"package":   args.Package,
		"test_name": args.TestName,
		"truncated": truncated,
		"output":    outStr,
	})
	return string(resp), nil
}

func isPathWithinAllowedDirs(clean string, allowedDirs []string) bool {
	if strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, dir := range allowedDirs {
		if dir == "" {
			continue
		}
		cleanDir := filepath.ToSlash(filepath.Clean(dir))
		if cleanDir == "." {
			return true
		}
		if clean == cleanDir || strings.HasPrefix(clean, strings.TrimSuffix(cleanDir, "/")+"/") {
			return true
		}
	}
	return false
}

func formatAllowedDirs(dirs []string) string {
	quoted := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		quoted = append(quoted, fmt.Sprintf("%q", dir))
	}
	return strings.Join(quoted, ", ")
}

func stripWorkspacePrefix(p string) string {
	switch {
	case p == "/workspace" || p == "/workspace/" || p == "workspace" || p == "workspace/":
		return "."
	case strings.HasPrefix(p, "/workspace/"):
		return strings.TrimPrefix(p, "/workspace/")
	case strings.HasPrefix(p, "workspace/"):
		return strings.TrimPrefix(p, "workspace/")
	default:
		return p
	}
}

func synthesizeWorkspaceEdits(baseDir, workDir, baseRevision string, frozenTestContents map[string]string) ([]contracts.Edit, error) {
	var relPaths []string
	var emptyDirs []string
	err := filepath.WalkDir(workDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p == workDir {
				return nil
			}
			entries, readErr := os.ReadDir(p)
			if readErr != nil {
				return readErr
			}
			if len(entries) == 0 {
				rel, err := filepath.Rel(workDir, p)
				if err != nil {
					return err
				}
				emptyDirs = append(emptyDirs, filepath.ToSlash(rel))
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("workspace contains unsupported path %q", p)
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
	sort.Strings(emptyDirs)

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
	// Preserve newly created empty leaf directories via .gitkeep because proposal
	// edits and Git trees only represent files.
	for _, relDir := range emptyDirs {
		if _, err := os.Stat(filepath.Join(baseDir, filepath.FromSlash(relDir))); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat base workspace dir %s: %w", relDir, err)
		}
		edits = append(edits, contracts.Edit{
			FilePath:     "workspace/" + relDir + "/.gitkeep",
			BaseRevision: baseRevision,
			Replacements: []contracts.Replacement{{Old: "", New: ""}},
		})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].FilePath < edits[j].FilePath })
	return edits, nil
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
	if *step < 0 || *step > len(contract.Steps) {
		return fmt.Errorf("invalid step %d", *step)
	}
	allowed := make(map[string]bool)
	allowedChecks := make(map[string]bool)
	if *step == 0 {
		for _, candidate := range contract.Steps {
			for _, path := range candidate.EditablePaths {
				allowed[path] = true
			}
			for _, id := range candidate.CheckIDs {
				allowedChecks[id] = true
			}
		}
	} else {
		assigned := contract.Steps[*step-1]
		for _, path := range assigned.EditablePaths {
			allowed[path] = true
		}
		for _, id := range assigned.CheckIDs {
			allowedChecks[id] = true
		}
	}
	for _, checkID := range proposal.CheckIDs {
		if !allowedChecks[checkID] {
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
		if len(edit.Replacements) != 1 {
			return fmt.Errorf("proposal edit %q must contain one whole-file replacement", edit.FilePath)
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
	output := flags.String("out", "", "evidence output outside the candidate root")
	timeout := flags.Duration("timeout", 10*time.Minute, "per-check timeout")
	maxOutput := flags.Int("max-output", 1<<20, "output byte limit")
	logDir := flags.String("log-dir", "", "bounded check log output directory")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *output == "" {
		return fmt.Errorf("evidence output is required")
	}
	if err := pathOutsideRoot(*root, *output); err != nil {
		return fmt.Errorf("evidence output: %w", err)
	}
	contractHash, err := evidence.HashFile(*contractPath)
	if err != nil {
		return err
	}
	checkIDs := splitList(*checks)
	if *logDir == "" {
		*logDir = filepath.Join(filepath.Dir(*output), "logs")
	}
	if err := pathOutsideRoot(*root, *logDir); err != nil {
		return fmt.Errorf("log directory: %w", err)
	}
	treeBefore, err := evidence.HashTree(*root)
	if err != nil {
		return err
	}
	report, err := verification.Run(context.Background(), *root, *taskID, *step, *candidateSHA, contractHash, checkIDs, *maxOutput, *timeout, *logDir)
	if err != nil {
		return err
	}
	treeAfter, err := evidence.HashTree(*root)
	if err != nil {
		return err
	}
	if treeBefore != treeAfter {
		return fmt.Errorf("candidate tree changed while trusted checks were running")
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(*output, append(data, '\n'), 0o600)
}

func pathOutsideRoot(root, target string) error {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absoluteTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absoluteRoot, absoluteTarget)
	if err != nil {
		return err
	}
	if relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))) {
		return fmt.Errorf("path %q must be outside candidate root %q", target, root)
	}
	return nil
}

func runValidateEvidence(args []string) error {
	flags := flag.NewFlagSet("validate-evidence", flag.ContinueOnError)
	evidencePath := flags.String("evidence", "", "evidence JSON")
	contractPath := flags.String("contract", "", "contract JSON")
	candidateSHA := flags.String("candidate-sha", "", "candidate revision")
	checks := flags.String("checks", "", "comma-separated checks")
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
	return controller.AcceptEvidence(report, *candidateSHA, contractHash, splitList(*checks), *protectedUnchanged)
}

func runPersistInitial(args []string) error {
	flags := flag.NewFlagSet("persist-initial", flag.ContinueOnError)
	root := flags.String("root", ".", "trusted control root")
	taskPath := flags.String("task", "", "task JSON")
	originalTaskPath := flags.String("task-source", "", "original task JSON used for job GUID")
	contractPath := flags.String("contract", "", "contract JSON")
	draftPath := flags.String("draft", "", "planner draft JSON")
	evidencePath := flags.String("evidence", "", "baseline evidence JSON")
	sourceSHA := flags.String("source-sha", "", "main source SHA")
	jobGUID := flags.String("job-guid", "", "job GUID")
	runtimeDigest := flags.String("runtime-digest", "", "runtime image digest")
	modelDigest := flags.String("model-digest", "", "model image digest")
	controllerDigest := flags.String("controller-digest", "", "controller image digest")
	issueNumber := flags.Int("issue-number", 0, "source issue number")
	runURL := flags.String("run-url", "", "workflow run URL")
	autoStart := flags.Bool("auto", false, "immediately transition to IMPLEMENTING so per-step runs start automatically")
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
		DraftPath: *draftPath, EvidencePath: *evidencePath,
		SourceSHA: *sourceSHA, JobGUID: *jobGUID,
		RuntimeDigest: *runtimeDigest, ModelDigest: *modelDigest,
		ControllerDigest: *controllerDigest,
		Repository:       os.Getenv("GITHUB_REPOSITORY"), IssueNumber: *issueNumber, RunURL: *runURL,
		AutoStart: *autoStart,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
}

func runPersistWork(args []string) error {
	flags := flag.NewFlagSet("persist-work", flag.ContinueOnError)
	controlRoot := flags.String("control-root", ".", "trusted control root")
	candidateRoot := flags.String("candidate-root", "", "applied candidate checkout")
	jobGUID := flags.String("job-guid", "", "job GUID")
	expectedSHA := flags.String("expected-state-sha", "", "state ref SHA")
	proposalPath := flags.String("proposal", "", "controller-generated proposal JSON")
	evidencePath := flags.String("evidence", "", "verification evidence JSON")
	runURL := flags.String("run-url", "", "workflow run URL")
	step := flags.Int("step", 0, "optional 1-based contract step to persist (0 persists all steps as final)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	owner, repository, err := githubRepository()
	if err != nil {
		return err
	}
	sha, err := controller.PersistWork(context.Background(), gh.Client{
		Owner: owner, Repository: repository, Token: os.Getenv("GH_TOKEN"),
	}, controller.PersistWorkOptions{
		ControlRoot: *controlRoot, CandidateRoot: *candidateRoot,
		JobGUID: *jobGUID, ExpectedStateSHA: *expectedSHA,
		ProposalPath: *proposalPath, EvidencePath: *evidencePath,
		Actor: os.Getenv("GITHUB_ACTOR"), RunURL: *runURL,
		Step: *step,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, sha)
	return nil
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
