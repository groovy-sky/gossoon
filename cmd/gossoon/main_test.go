package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/inference"
	"github.com/groovy-sky/gossoon/internal/mcpserver"
)

func TestRunPlanWritesTestFileAndAssemblesContract(t *testing.T) {
	t.Run("with scaffold", func(t *testing.T) { testRunPlan(t, "stop", 1) })
	// A scaffold that runs on is neither retried nor fatal.
	t.Run("truncated scaffold", func(t *testing.T) { testRunPlan(t, "length", 0) })
}

func testRunPlan(t *testing.T, scaffoldFinish string, wantScaffoldFiles int) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	artifacts := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(dir, "task.json")
	task := contracts.Task{
		TaskID: "fixture", Requirements: []string{"Return a greeting."},
		SourceRevision: strings.Repeat("a", 40),
	}
	writeTestJSON(t, taskPath, task)

	calls := 0
	scaffoldJSON := `{"schema_version":1,"files":[{"path":"workspace/greeter/greeter.go","content":"package greeter\n\nfunc Greet() string { return \"\" }\n"}]}`
	testSpecJSON := `{"schema_version":1,"summary":"Verify Greet returns a greeting","tests":[{"name":"TestGreet","kind":"pkg","min_go_files":1,"min_test_funcs":2,"require_test_patterns":["greet"]}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			calls++
			switch calls {
			case 1:
				_ = json.NewEncoder(w).Encode(modelResponse("draft ready", "stop", nil))
			case 2:
				_ = json.NewEncoder(w).Encode(modelResponse(`{"schema_version":1,"steps":[{"summary":"Implement greeting","editable_path":"workspace/greeter/","requirement_ids":["R1"]}]}`, "stop", nil))
			case 3:
				_ = json.NewEncoder(w).Encode(modelResponse(scaffoldJSON, scaffoldFinish, nil))
			case 4:
				_ = json.NewEncoder(w).Encode(modelResponse(testSpecJSON, "stop", nil))
			default:
				t.Errorf("unexpected completion call %d", calls)
				http.Error(w, "unexpected completion", http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	if err := runPlan([]string{
		"--root", repoRoot,
		"--endpoint", server.URL,
		"--task", taskPath,
		"--workspace-dir", workspace,
		"--artifacts", artifacts,
	}); err != nil {
		t.Fatal(err)
	}
	contractData, err := os.ReadFile(filepath.Join(artifacts, "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract contracts.Contract
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatal(err)
	}
	if contract.Steps[0].ID != 1 || contract.AcceptanceTests[0].ID != "T1" {
		t.Fatalf("controller IDs were not assigned: %+v", contract)
	}
	if !strings.Contains(contract.TestFiles[0].Content, "func TestGreet_Step01(t *testing.T)") {
		t.Fatalf("controller did not suffix and render the Go test content: %s", contract.TestFiles[0].Content)
	}
	if len(contract.ScaffoldFiles) != wantScaffoldFiles {
		t.Fatalf("contract scaffold_files = %+v, want %d", contract.ScaffoldFiles, wantScaffoldFiles)
	}
	if _, err := os.Stat(filepath.Join(workspace, "greeter", "step_01_fixture_test.go")); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("completion calls = %d, want 4", calls)
	}
}

func TestRunPlanRetriesWithFreshPromptAfterRejectedGoTest(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	artifacts := filepath.Join(dir, "artifacts")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(dir, "task.json")
	task := contracts.Task{
		TaskID: "fixture", Requirements: []string{"Return a greeting."},
		SourceRevision: strings.Repeat("a", 40),
	}
	writeTestJSON(t, taskPath, task)

	calls := 0
	scaffoldJSON := `{"schema_version":1,"files":[{"path":"workspace/greeter/greeter.go","content":"package greeter\n\nfunc Greet() string { return \"\" }\n"}]}`
	badSpec := `{"schema_version":1,"summary":"Empty fs","tests":[{"name":"TestGreet","kind":"fs"}]}`
	goodSpec := `{"schema_version":1,"summary":"Verify Greet","tests":[{"name":"TestGreet","kind":"pkg","min_go_files":1,"min_test_funcs":2,"require_test_patterns":["greet"]}]}`
	var retryPrompts []string
	var testTemps []float64
	var retryMessageCount int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_ = json.NewEncoder(w).Encode(map[string]any{"prompt": "rendered"})
		case "/tokenize":
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens": []int{1, 2, 3}})
		case "/v1/chat/completions":
			calls++
			var req struct {
				Temperature float64 `json:"temperature"`
				Messages    []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch calls {
			case 1:
				_ = json.NewEncoder(w).Encode(modelResponse("draft ready", "stop", nil))
			case 2:
				_ = json.NewEncoder(w).Encode(modelResponse(`{"schema_version":1,"steps":[{"summary":"Implement greeting","editable_path":"workspace/greeter","requirement_ids":["R1"]}]}`, "stop", nil))
			case 3:
				_ = json.NewEncoder(w).Encode(modelResponse(scaffoldJSON, "stop", nil))
			case 4:
				testTemps = append(testTemps, req.Temperature)
				_ = json.NewEncoder(w).Encode(modelResponse(badSpec, "stop", nil))
			case 5, 6, 7:
				// Repeat identical invalid spec to verify no early exit.
				testTemps = append(testTemps, req.Temperature)
				retryMessageCount = len(req.Messages)
				if len(req.Messages) > 1 {
					retryPrompts = append(retryPrompts, req.Messages[1].Content)
				}
				_ = json.NewEncoder(w).Encode(modelResponse(badSpec, "stop", nil))
			case 8:
				testTemps = append(testTemps, req.Temperature)
				if len(req.Messages) > 1 {
					retryPrompts = append(retryPrompts, req.Messages[1].Content)
				}
				_ = json.NewEncoder(w).Encode(modelResponse(goodSpec, "stop", nil))
			default:
				t.Errorf("unexpected completion call %d", calls)
				http.Error(w, "unexpected completion", http.StatusInternalServerError)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	if err := runPlan([]string{
		"--root", repoRoot,
		"--endpoint", server.URL,
		"--task", taskPath,
		"--workspace-dir", workspace,
		"--artifacts", artifacts,
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 8 {
		t.Fatalf("completion calls = %d, want 8", calls)
	}
	if retryMessageCount != 2 {
		t.Fatalf("retry message count = %d, want 2 (fresh conversation)", retryMessageCount)
	}
	if len(testTemps) != 5 || testTemps[0] >= testTemps[1] || testTemps[1] >= testTemps[2] {
		t.Fatalf("expected increasing retry temperatures, got %v", testTemps)
	}
	if len(retryPrompts) != 4 {
		t.Fatalf("expected 4 retry prompts, got %d", len(retryPrompts))
	}
	if !strings.Contains(retryPrompts[0], "## Previous Rejected JSON") {
		t.Fatalf("attempt 2 retry prompt should include previous rejected JSON: %s", retryPrompts[0])
	}
	finalPrompt := retryPrompts[len(retryPrompts)-1]
	if strings.Contains(finalPrompt, "## Previous Rejected JSON") {
		t.Fatalf("final attempt retry prompt should omit previous rejected JSON: %s", finalPrompt)
	}
	if !strings.Contains(finalPrompt, "## Previous Attempt Error") {
		t.Fatalf("final attempt retry prompt should still include error: %s", finalPrompt)
	}
	attempt1, err := os.ReadFile(filepath.Join(artifacts, "step-01-test-attempt-01.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(attempt1), "dirs or files") || !strings.Contains(string(attempt1), "spec_raw") {
		t.Fatalf("attempt 1 artifact did not capture rejection details: %s", attempt1)
	}
}

func TestMaterializeStepScaffoldAndUntouchedStubCheck(t *testing.T) {
	candidate := t.TempDir()
	ws := filepath.Join(candidate, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-existing file must not be overwritten.
	existingPath := filepath.Join(ws, "core", "existing.go")
	if err := os.WriteFile(existingPath, []byte("package core\n\nfunc Real() int { return 42 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	step := contracts.Step{ID: 1, EditablePaths: []string{"workspace/core"}}
	scaffoldFiles := []contracts.ScaffoldFile{
		{Path: "workspace/core/existing.go", Content: "package core\n\nfunc Real() int { return 0 }\n"},
		{Path: "workspace/core/stub.go", Content: "package core\n\nfunc Stub() int { return 0 }\n"},
		{Path: "workspace/other/skip.go", Content: "package other\n"},
	}
	materialized, err := materializeStepScaffold(candidate, scaffoldFiles, step, []contracts.Step{step}, map[string]string{})
	if err != nil {
		t.Fatalf("materializeStepScaffold failed: %v", err)
	}
	if len(materialized) != 1 || materialized[0] != "workspace/core/stub.go" {
		t.Fatalf("materialized = %v, want [workspace/core/stub.go]", materialized)
	}
	gotExisting, err := os.ReadFile(existingPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gotExisting), "return 42") {
		t.Fatalf("existing file was overwritten: %s", gotExisting)
	}

	before, err := snapshotWorkspace(ws)
	if err != nil {
		t.Fatal(err)
	}
	untouched, err := untouchedMaterializedStubs(ws, before, materialized)
	if err != nil {
		t.Fatal(err)
	}
	if len(untouched) != 1 || untouched[0] != "workspace/core/stub.go" {
		t.Fatalf("expected untouched stub to be reported, got %v", untouched)
	}

	// Modify stub -> should no longer be reported as untouched.
	if err := os.WriteFile(filepath.Join(ws, "core", "stub.go"), []byte("package core\n\nfunc Stub() int { return 7 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	untouched, err = untouchedMaterializedStubs(ws, before, materialized)
	if err != nil {
		t.Fatal(err)
	}
	if len(untouched) != 0 {
		t.Fatalf("expected modified stub not to be reported as untouched, got %v", untouched)
	}
}

func TestMaterializeStarterUnitTestFilesAndFrozenSuggestion(t *testing.T) {
	candidate := t.TempDir()
	ws := filepath.Join(candidate, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "tetris", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	step := contracts.Step{ID: 1, EditablePaths: []string{"workspace/tetris/core"}}
	frozenPath := "workspace/tetris/core/step_01_issue-19_test.go"
	frozen := map[string]string{frozenPath: "package core\n"}
	pkgTests := []contracts.TestFile{{
		Path:    frozenPath,
		Step:    1,
		Content: "package core\n// found %d runnable non-frozen Test* function(s)\n",
	}}
	if err := os.WriteFile(filepath.Join(candidate, filepath.FromSlash(frozenPath)), []byte(pkgTests[0].Content), 0o444); err != nil {
		t.Fatal(err)
	}

	created, err := materializeStarterUnitTestFiles(candidate, step, 1, pkgTests, frozen)
	if err != nil {
		t.Fatalf("materializeStarterUnitTestFiles failed: %v", err)
	}
	if len(created) != 1 || created[0] != "workspace/tetris/core/core_test.go" {
		t.Fatalf("created = %v, want [workspace/tetris/core/core_test.go]", created)
	}
	before, err := snapshotWorkspace(ws)
	if err != nil {
		t.Fatal(err)
	}
	// If untouched after step passes, starter file is cleaned up.
	if err := removeUntouchedStarterFiles(candidate, before, created); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "tetris", "core", "core_test.go")); !os.IsNotExist(err) {
		t.Fatalf("expected untouched starter test file to be removed, stat err=%v", err)
	}

	// Frozen path rejection suggests the sibling non-frozen unit test file.
	if got := suggestedUnitTestPath("tetris/core/step_01_issue-19_test.go"); got != "tetris/core/core_test.go" {
		t.Fatalf("suggestedUnitTestPath = %q, want tetris/core/core_test.go", got)
	}
}

func TestTwoLayerTestingHelpers(t *testing.T) {
	unitRendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify game move rules",
		Tests: []contracts.TestCaseSpec{{
			Name: "TestMove_Step01",
			Kind: "unit",
			Body: `if 1+1 != 2 { t.Fatal("bad math") }`,
		}},
	}, "workspace/tictactoe/step_01_test.go", "tictactoe")
	if err != nil {
		t.Fatalf("render unit test: %v", err)
	}
	pkgRendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify AST gate",
		Tests: []contracts.TestCaseSpec{{
			Name:                "TestCore_Step02",
			Kind:                "pkg",
			MinGoFiles:          1,
			MinTestFuncs:        2,
			RequireTestPatterns: []string{"move"},
		}},
	}, "workspace/tictactoe/step_02_test.go", "tictactoe")
	if err != nil {
		t.Fatalf("render pkg test: %v", err)
	}
	fsRendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify layout",
		Tests: []contracts.TestCaseSpec{{
			Name: "TestLayout_Step03",
			Kind: "fs",
			Dirs: []string{"core"},
		}},
	}, "workspace/tictactoe/step_03_test.go", "tictactoe")
	if err != nil {
		t.Fatalf("render fs test: %v", err)
	}
	cliRendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify CLI",
		Tests: []contracts.TestCaseSpec{{
			Name:     "TestCLI_Step04",
			Kind:     "cli",
			CLICases: []contracts.CLICaseSpec{{Name: "help", Args: []string{"--help"}}},
		}},
	}, "workspace/tictactoe/cmd/tictactoe/step_04_test.go", "main")
	if err != nil {
		t.Fatalf("render cli test: %v", err)
	}

	tests := []contracts.TestFile{
		{Path: "workspace/tictactoe/step_01_test.go", Step: 1, Content: unitRendered},
		{Path: "workspace/tictactoe/step_02_test.go", Step: 2, Content: pkgRendered},
		{Path: "workspace/tictactoe/step_03_test.go", Step: 3, Content: fsRendered},
		{Path: "workspace/tictactoe/cmd/tictactoe/step_04_test.go", Step: 4, Content: cliRendered},
	}

	if stepRequiresUnitTests(1, tests) || !stepHasBehavioralUnitTests(1, tests) {
		t.Fatalf("step 1 (unit): requireUnitTests=%v behavioral=%v, want false/true",
			stepRequiresUnitTests(1, tests), stepHasBehavioralUnitTests(1, tests))
	}
	if !stepRequiresUnitTests(2, tests) || stepHasBehavioralUnitTests(2, tests) {
		t.Fatalf("step 2 (pkg): requireUnitTests=%v behavioral=%v, want true/false",
			stepRequiresUnitTests(2, tests), stepHasBehavioralUnitTests(2, tests))
	}
	if stepRequiresUnitTests(3, tests) || stepHasBehavioralUnitTests(3, tests) {
		t.Fatalf("step 3 (fs): requireUnitTests=%v behavioral=%v, want false/false",
			stepRequiresUnitTests(3, tests), stepHasBehavioralUnitTests(3, tests))
	}
	if stepRequiresUnitTests(4, tests) || stepHasBehavioralUnitTests(4, tests) {
		t.Fatalf("step 4 (cli): requireUnitTests=%v behavioral=%v, want false/false",
			stepRequiresUnitTests(4, tests), stepHasBehavioralUnitTests(4, tests))
	}

	step := contracts.Step{
		ID:            1,
		EditablePaths: []string{"workspace/tictactoe"},
		PlannedFiles:  []string{"workspace/tictactoe/game.go", "workspace/tictactoe/game_test.go"},
	}
	filtered := stepForPlannedMaterialization(step, false)
	if len(filtered.PlannedFiles) != 1 || filtered.PlannedFiles[0] != "workspace/tictactoe/game.go" {
		t.Fatalf("filtered PlannedFiles = %v, want [workspace/tictactoe/game.go]", filtered.PlannedFiles)
	}
	kept := stepForPlannedMaterialization(step, true)
	if len(kept.PlannedFiles) != 2 {
		t.Fatalf("kept PlannedFiles = %v, want 2 entries", kept.PlannedFiles)
	}
}

func TestScaffoldOwnershipAndEditableGoOutline(t *testing.T) {
	candidate := t.TempDir()
	ws := filepath.Join(candidate, "workspace")
	if err := os.MkdirAll(filepath.Join(ws, "tetris", "core"), 0o755); err != nil {
		t.Fatal(err)
	}

	step1 := contracts.Step{ID: 1, EditablePaths: []string{"workspace/tetris"}}
	step2 := contracts.Step{ID: 2, EditablePaths: []string{"workspace/tetris/core"}}
	step3 := contracts.Step{ID: 3, EditablePaths: []string{"workspace/tetris/cmd/tetris"}}
	allSteps := []contracts.Step{step1, step2, step3}

	scaffoldFiles := []contracts.ScaffoldFile{
		{Path: "workspace/tetris/core/board.go", Content: "package core\n\ntype Board struct{}\n\nfunc NewBoard() *Board { return &Board{} }\n"},
		{Path: "workspace/tetris/cmd/tetris/main.go", Content: "package main\n\nfunc main() {}\n"},
	}

	// Step 1 (parent dir) must not prematurely materialize stubs owned by steps 2 and 3.
	mat1, err := materializeStepScaffold(candidate, scaffoldFiles, step1, allSteps, map[string]string{})
	if err != nil {
		t.Fatalf("step 1 materializeStepScaffold failed: %v", err)
	}
	if len(mat1) != 0 {
		t.Fatalf("expected parent step 1 to skip child-owned stubs, materialized %v", mat1)
	}

	// Step 2 materializes its own core stub.
	mat2, err := materializeStepScaffold(candidate, scaffoldFiles, step2, allSteps, map[string]string{})
	if err != nil {
		t.Fatalf("step 2 materializeStepScaffold failed: %v", err)
	}
	if len(mat2) != 1 || mat2[0] != "workspace/tetris/core/board.go" {
		t.Fatalf("step 2 materialized = %v, want [workspace/tetris/core/board.go]", mat2)
	}
}

func TestLightweightTestsAndExecutorGuardrails(t *testing.T) {
	// 2. go_test_func runs full package on *_StepNN or empty test_name, and mounts optional GOCACHE.
	cacheDir := t.TempDir()
	args, err := buildGoTestFuncDockerArgs("1000:1000", "candidate", "ghcr.io/groovy-sky/gossoon-verifier:latest", "tetris/core", "TestCore_Step02", cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "-run") {
		t.Fatalf("expected *_StepNN test_name to run full package without -run, got: %s", joined)
	}
	if !strings.Contains(joined, ":/tmp/go-cache:rw") {
		t.Fatalf("expected GOCACHE volume mount, got: %s", joined)
	}

	// 3. write_file rejects non-*_test.go files that import "testing".
	ws := t.TempDir()
	badTestArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/core/test_game.go",
		"content": "package core\n\nimport \"testing\"\n\nfunc TestGame(t *testing.T) {}\n",
	})
	if _, _, err := normalizeMCPToolParams("write_file", badTestArgs, ws, []string{"tetris/core"}, nil, "", false, true); err == nil || !strings.Contains(err.Error(), `imports "testing"`) {
		t.Fatalf("expected non-*_test.go importing testing to be rejected, got err=%v", err)
	}

	// 4. formatStepAcceptanceTests summarizes pkg AST-gate tests instead of dumping 110 lines of boilerplate.
	rendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Core contract",
		Tests: []contracts.TestCaseSpec{{
			Name:                "TestCore_Step02",
			Kind:                "pkg",
			MinGoFiles:          1,
			MinTestFuncs:        3,
			RequireTestPatterns: []string{"move", "collision"},
		}},
	}, "workspace/tetris/core/step_02_test.go", "core")
	if err != nil {
		t.Fatal(err)
	}
	summary := formatStepAcceptanceTests(2, []contracts.TestFile{{
		Path:    "workspace/tetris/core/step_02_test.go",
		Step:    2,
		Content: rendered,
	}})
	if strings.Contains(summary, "token.NewFileSet") || len(summary) >= len(rendered)/2 {
		t.Fatalf("expected compact pkg test summary, got:\n%s", summary)
	}
	for _, want := range []string{"TestCore_Step02", "min_go_files: 1", "min_test_funcs: 3", `"move", "collision"`} {
		if !strings.Contains(summary, want) {
			t.Fatalf("pkg summary missing %q:\n%s", want, summary)
		}
	}

	// Multi-test files must not be summarized so secondary tests are never hidden.
	multiRendered, err := contracts.RenderStepTest(contracts.StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Mixed pkg and fs",
		Tests: []contracts.TestCaseSpec{
			{Name: "TestCore_Step02", Kind: "pkg", MinGoFiles: 1, MinTestFuncs: 2},
			{Name: "TestReadme_Step02", Kind: "fs", Files: []contracts.FileCheck{{Path: "README.md"}}},
		},
	}, "workspace/tetris/core/step_02_test.go", "core")
	if err != nil {
		t.Fatal(err)
	}
	multiSummary := formatStepAcceptanceTests(2, []contracts.TestFile{{
		Path:    "workspace/tetris/core/step_02_test.go",
		Step:    2,
		Content: multiRendered,
	}})
	if !strings.Contains(multiSummary, "TestReadme_Step02") {
		t.Fatalf("multi-test acceptance file lost second test:\n%s", multiSummary)
	}
}

func TestInferGoPackageNameCmdUsesMain(t *testing.T) {
	cases := map[string]string{
		"workspace":                  "main",
		"workspace/tetris":           "tetris",
		"workspace/tetris/game":      "game",
		"workspace/tetris/cmd/tetris": "main",
		"workspace/cmd/cli":          "main",
	}
	for in, want := range cases {
		if got := inferGoPackageName(in); got != want {
			t.Errorf("inferGoPackageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildPlannerTestPromptHandlesNonGoAndSyntaxRetries(t *testing.T) {
	docPrompt := buildPlannerTestPrompt(
		"assignment", "tetris/step_06_test.go", "tetris",
		errors.New(`planner test path "tetris/README.md" must end with _test.go`),
		"tetris/README.md", "# Tetris\nRun with `go run ./workspace/tetris/cmd/tetris`\n",
	)
	if strings.Contains(docPrompt, "## Previous Rejected File") || strings.Contains(docPrompt, "# Tetris") {
		t.Fatalf("non-Go rejected content should not be echoed into Go test retry prompt: %s", docPrompt)
	}
	if !strings.Contains(docPrompt, `Do NOT write "tetris/README.md" directly`) || !strings.Contains(docPrompt, "os.ReadFile") {
		t.Fatalf("doc retry prompt missing non-Go test guidance: %s", docPrompt)
	}

	implPrompt := buildPlannerTestPrompt(
		"assignment", "tetris/core/step_02_test.go", "core",
		errors.New(`planner test path "tetris/core/game.go" must end with _test.go`),
		"tetris/core/game.go", "package core\n\ntype Game struct{}\n",
	)
	if !strings.Contains(implPrompt, `Do NOT write implementation file "tetris/core/game.go"`) ||
		!strings.Contains(implPrompt, "tetris/core/step_02_test.go") ||
		strings.Contains(implPrompt, "os.ReadFile") {
		t.Fatalf("impl retry prompt missing planner-vs-implementation guidance: %s", implPrompt)
	}

	largeContent := strings.Repeat("package tetris\n", 400)
	syntaxPrompt := buildPlannerTestPrompt(
		"assignment", "tetris/step_06_test.go", "tetris",
		errors.New(`invalid Go test in "tetris/step_06_test.go": string literal not terminated`),
		"tetris/step_06_test.go", largeContent,
	)
	if !strings.Contains(syntaxPrompt, "## Previous Rejected File (tetris/step_06_test.go)") ||
		!strings.Contains(syntaxPrompt, "1: package tetris") ||
		!strings.Contains(syntaxPrompt, "omitted") ||
		!strings.Contains(syntaxPrompt, "cannot contain raw newlines") {
		t.Fatalf("syntax retry prompt did not include bounded line-numbered content and multiline string guidance: %s", syntaxPrompt)
	}

	raw, _ := json.Marshal(map[string]any{"path": "tetris/README.md", "content": "# Tetris"})
	_, _, err := normalizeMCPToolParams("write_file", raw, "", []string{"tetris"}, nil, "tetris/step_06_test.go", true, true)
	if err == nil || !strings.Contains(err.Error(), "tetris/step_06_test.go") || !strings.Contains(err.Error(), "os.ReadFile") {
		t.Fatalf("expected non-Go test rejection to suggest target test file and os.ReadFile, got: %v", err)
	}

	multilineGo := "package render\n\nimport \"testing\"\n\nfunc TestBoard(t *testing.T) {\n\ts := \"line1\nline2\"\n\t_ = s\n}\n"
	rawMultiline, _ := json.Marshal(map[string]any{"path": "tetris/render/step_04_test.go", "content": multilineGo})
	_, _, err = normalizeMCPToolParams("write_file", rawMultiline, "", []string{"tetris/render"}, nil, "tetris/render/step_04_test.go", true, true)
	if err == nil || !strings.Contains(err.Error(), "cannot span multiple lines") || strings.Contains(err.Error(), "comments-only stubs") {
		t.Fatalf("expected targeted multiline string guidance without stub hint, got: %v", err)
	}

	noTestGo := "package render\n\nfunc Helper() {}\n"
	rawNoTest, _ := json.Marshal(map[string]any{"path": "tetris/render/step_04_test.go", "content": noTestGo})
	_, _, err = normalizeMCPToolParams("write_file", rawNoTest, "", []string{"tetris/render"}, nil, "tetris/render/step_04_test.go", true, true)
	if err == nil || !strings.Contains(err.Error(), "func Test...(t *testing.T)") {
		t.Fatalf("expected runnable Go test hint for stub-only file, got: %v", err)
	}
}

func TestFileBackedWorkIsSynthesizedIntoProposal(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	dir := t.TempDir()
	baseRev := strings.Repeat("a", 40)
	baseWorkspace := filepath.Join(dir, "base-workspace")
	doerWorkspace := filepath.Join(dir, "doer-workspace")
	for _, root := range []string{baseWorkspace, doerWorkspace} {
		if err := os.MkdirAll(filepath.Join(root, "greeter"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	existing := "package greeter\n"
	for _, root := range []string{baseWorkspace, doerWorkspace} {
		if err := os.WriteFile(filepath.Join(root, "greeter", "existing.go"), []byte(existing), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	frozen := "package greeter\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) { t.Helper() }\n"
	if err := os.WriteFile(filepath.Join(doerWorkspace, "greeter", "greeter_test.go"), []byte(frozen), 0o444); err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(dir, "task.json")
	contractPath := filepath.Join(dir, "contract.json")
	proposalPath := filepath.Join(dir, "proposal.json")
	task := contracts.Task{TaskID: "fixture", Requirements: []string{"Return a greeting."}, SourceRevision: baseRev}
	contract := contracts.Contract{
		SchemaVersion: 2,
		TaskID:        task.TaskID,
		Requirements:  []contracts.Requirement{{ID: "R1", Text: task.Requirements[0]}},
		AcceptanceTests: []contracts.AcceptanceTest{{
			ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1,
		}},
		TestFiles: []contracts.TestFile{{
			Path: "workspace/greeter/greeter_test.go", Content: frozen, CommandID: "go-test", Step: 1,
		}},
		Steps: []contracts.Step{{
			ID: 1, Summary: "Implement greeter", EditablePaths: []string{"workspace/greeter"},
			CheckIDs: []string{"go-test", "go-vet", "module-tidy-check"},
		}},
	}
	writeTestJSON(t, taskPath, task)
	writeTestJSON(t, contractPath, contract)
	if err := os.WriteFile(filepath.Join(doerWorkspace, "greeter", "greeter.go"),
		[]byte("package greeter\n\nfunc Greet() string { return \"hello\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(doerWorkspace, "greeter", "existing.go"),
		[]byte("package greeter\n\nfunc Hello() string { return \"hi\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	edits, err := synthesizeWorkspaceEdits(baseWorkspace, doerWorkspace, baseRev,
		map[string]string{"workspace/greeter/greeter_test.go": frozen})
	if err != nil {
		t.Fatal(err)
	}
	writeTestJSON(t, proposalPath, contracts.DoerResult{
		Status: "ready_for_verification", Summary: "implemented greeter",
		Edits: edits, CheckIDs: []string{"go-test"},
	})
	candidateRoot := filepath.Join(dir, "candidate")
	if err := os.MkdirAll(filepath.Join(candidateRoot, "workspace", "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(candidateRoot, "workspace", "greeter", "existing.go"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runApplyProposal([]string{
		"--root", candidateRoot,
		"--control-root", repoRoot,
		"--proposal", proposalPath,
		"--task", taskPath,
		"--contract", contractPath,
		"--step", "0",
		"--expected-revision", baseRev,
		"--actual-revision", baseRev,
	}); err != nil {
		t.Fatal(err)
	}
	for path, substring := range map[string]string{
		"greeter.go":  "func Greet()",
		"existing.go": "func Hello()",
	} {
		data, err := os.ReadFile(filepath.Join(candidateRoot, "workspace", "greeter", path))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), substring) {
			t.Fatalf("%s does not contain %q", path, substring)
		}
	}
}

func TestSynthesizeWorkspaceEditsPreservesNewEmptyDirectories(t *testing.T) {
	dir := t.TempDir()
	baseWorkspace := filepath.Join(dir, "base", "workspace")
	workWorkspace := filepath.Join(dir, "work", "workspace")
	for _, d := range []string{
		filepath.Join(baseWorkspace, "tetris", "existing-empty"),
		filepath.Join(workWorkspace, "tetris", "existing-empty"),
		filepath.Join(workWorkspace, "tetris", "board"),
		filepath.Join(workWorkspace, "tetris", "scoring"),
		filepath.Join(workWorkspace, "tetris", "cmd", "tetris"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workWorkspace, "tetris", "board", "board.go"),
		[]byte("package board\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	edits, err := synthesizeWorkspaceEdits(baseWorkspace, workWorkspace, "abc123", nil)
	if err != nil {
		t.Fatalf("synthesizeWorkspaceEdits failed: %v", err)
	}
	got := make([]string, 0, len(edits))
	for _, edit := range edits {
		got = append(got, edit.FilePath)
	}
	want := []string{
		"workspace/tetris/board/board.go",
		"workspace/tetris/cmd/tetris/.gitkeep",
		"workspace/tetris/scoring/.gitkeep",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got edits %v, want %v", got, want)
	}
}

func TestValidateStepTestResultRejectsOutsidePath(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "greeter")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	result := contracts.StepTestResult{
		Status: "ready", Summary: "test", Path: "workspace/other/test_test.go",
	}
	step := contracts.DraftStep{EditablePath: "workspace/greeter"}
	if err := validateStepTestResult(result, step, root, nil, nil); err == nil {
		t.Fatal("expected outside path to fail")
	}
}

func TestValidateStepTestResultRejectsExistingFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "greeter")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("package greeter\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) { t.Helper() }\n")
	path := filepath.Join(dir, "greeter_test.go")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := snapshotWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	result := contracts.StepTestResult{
		Status: "ready", Summary: "test", Path: "workspace/greeter/greeter_test.go",
	}
	step := contracts.DraftStep{EditablePath: "workspace/greeter"}
	if err := validateStepTestResult(result, step, root, nil, before); err == nil {
		t.Fatal("expected existing test file to fail")
	}
}

func TestValidateStepTestResultRejectsExtraChanges(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	before, err := snapshotWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	testPath := filepath.Join(root, "greeter", "greeter_test.go")
	if err := os.WriteFile(testPath,
		[]byte("package greeter\n\nimport \"testing\"\n\nfunc TestGreet(t *testing.T) { t.Helper() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "greeter", "implementation.go"),
		[]byte("package greeter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := contracts.StepTestResult{
		Status: "ready", Summary: "test", Path: "workspace/greeter/greeter_test.go",
	}
	step := contracts.DraftStep{EditablePath: "workspace/greeter"}
	if err := validateStepTestResult(result, step, root, nil, before); err == nil {
		t.Fatal("expected extra planner-session change to fail")
	}
}

func TestValidateStepWorkspaceChangesRejectsOtherPath(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"allowed", "other"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	before, err := snapshotWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "allowed", "good.go"), []byte("package allowed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	step := contracts.Step{EditablePaths: []string{"workspace/allowed"}}
	if err := validateStepWorkspaceChanges(root, before, step, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other", "bad.go"), []byte("package other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateStepWorkspaceChanges(root, before, step, nil); err == nil {
		t.Fatal("expected out-of-step change to fail")
	}
}

func TestFeedbackDockerArgsUsesAbsoluteVolumePaths(t *testing.T) {
	args, err := feedbackDockerArgs(
		"artifacts/feedback-step-01-attempt-01/container-id",
		"1000:1000",
		"candidate",
		"artifacts/feedback-step-01-attempt-01/input",
		"artifacts/feedback-step-01-attempt-01/out",
		"ghcr.io/groovy-sky/gossoon-verifier:latest",
		"golang-cli-tetris",
		strings.Repeat("a", 64),
		1,
		[]string{"go-test"},
		config.Limits{CheckTimeoutSeconds: 60},
	)
	if err != nil {
		t.Fatal(err)
	}
	volumeCount := 0
	hasExecTmpfs := false
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "--tmpfs" && args[i+1] == "/tmp:rw,exec,nosuid,nodev" {
			hasExecTmpfs = true
		}
		if args[i] != "--volume" {
			continue
		}
		volumeCount++
		hostPath, _, ok := strings.Cut(args[i+1], ":")
		if !ok || !filepath.IsAbs(hostPath) {
			t.Fatalf("volume %q does not use an absolute host path", args[i+1])
		}
	}
	if volumeCount != 3 {
		t.Fatalf("volume count = %d, want 3", volumeCount)
	}
	if !hasExecTmpfs {
		t.Fatalf("expected --tmpfs /tmp:rw,exec,nosuid,nodev in docker args: %v", args)
	}
}

func TestBuildDraftRepairPromptListsAllRequirementIDsAndPreviousJSON(t *testing.T) {
	task := contracts.Task{
		TaskID:         "issue-5",
		Requirements:   []string{"Build Tetris", "Use only Go stdlib"},
		SourceRevision: "abc",
	}
	prompt := buildDraftRepairPrompt(
		"# Task\n...",
		task,
		[]byte(`{"schema_version":1,"steps":[{"summary":"init","editable_path":"workspace/tetris","requirement_ids":["R1"]}]}`),
		errors.New(`draft is missing requirement_ids R2`),
	)
	for _, want := range []string{
		"## Previous Draft Validation Error",
		"missing requirement_ids R2",
		"## Previous Draft JSON",
		`"requirement_ids":["R1"]`,
		"R1, R2",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("draft repair prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestLocalMCPExecutorConstrainsPlannerWriteFilePath(t *testing.T) {
	srv, err := mcpserver.New(t.TempDir(), mcpserver.Limits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plannerExec := &localMCPExecutor{
		server:        srv,
		suggestedFile: "tetris/core/step_02_test.go",
		requireGoTest: true,
	}
	tools, err := plannerExec.DiscoverTools(context.Background(), "coreutils_", []string{"write_file"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 {
		t.Fatalf("discovered %d tools, want 1", len(tools))
	}
	fn := tools[0].(map[string]any)["function"].(map[string]any)
	params := fn["parameters"].(map[string]any)
	pathSchema := params["properties"].(map[string]any)["path"].(map[string]any)
	enumVal, ok := pathSchema["enum"].([]string)
	if !ok || len(enumVal) != 1 || enumVal[0] != "tetris/core/step_02_test.go" {
		t.Fatalf("planner write_file path enum = %#v, want [tetris/core/step_02_test.go]", pathSchema["enum"])
	}

	executorExec := &localMCPExecutor{
		server:        srv,
		suggestedFile: "tetris/core/step_02_test.go",
		requireGoTest: false,
	}
	execTools, err := executorExec.DiscoverTools(context.Background(), "coreutils_", []string{"write_file"})
	if err != nil {
		t.Fatal(err)
	}
	execParams := execTools[0].(map[string]any)["function"].(map[string]any)["parameters"].(map[string]any)
	execPathSchema := execParams["properties"].(map[string]any)["path"].(map[string]any)
	if _, hasEnum := execPathSchema["enum"]; hasEnum {
		t.Fatalf("executor write_file should not constrain path enum: %#v", execPathSchema)
	}
}

func TestRunVerifyRejectsCandidateTreeMutation(t *testing.T) {
	root := t.TempDir()
	contractPath := filepath.Join(t.TempDir(), "contract.json")
	output := filepath.Join(t.TempDir(), "evidence.json")
	for path, content := range map[string]string{
		"go.mod":   "module example.com/mutation\n\ngo 1.24\n",
		"value.go": "package mutation\n",
		"value_test.go": `package mutation

import (
	"os"
	"testing"
)

func TestMutation(t *testing.T) {
	if err := os.WriteFile("created-by-test.txt", []byte("mutated"), 0o600); err != nil {
		t.Fatal(err)
	}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(contractPath, []byte(`{"schema_version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runVerify([]string{
		"--root", root,
		"--checks", "go-test",
		"--candidate-sha", "candidate",
		"--contract", contractPath,
		"--task-id", "mutation",
		"--out", output,
	})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("tree mutation was not rejected: %v", err)
	}
}

func TestRunVerifyRejectsOutputInsideCandidate(t *testing.T) {
	root := t.TempDir()
	contractPath := filepath.Join(t.TempDir(), "contract.json")
	if err := os.WriteFile(contractPath, []byte(`{"schema_version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runVerify([]string{
		"--root", root,
		"--checks", "go-test",
		"--candidate-sha", "candidate",
		"--contract", contractPath,
		"--task-id", "fixture",
		"--out", filepath.Join(root, "evidence.json"),
	})
	if err == nil || !strings.Contains(err.Error(), "outside candidate root") {
		t.Fatalf("inside output was not rejected: %v", err)
	}
}

func TestOrchestrationContextLeavesWorkflowReserve(t *testing.T) {
	limits := config.Limits{WorkflowTimeoutMinutes: 120}
	ctx, cancel, err := orchestrationContext(limits)
	if err != nil {
		t.Fatal(err)
	}
	deadline, ok := ctx.Deadline()
	cancel()
	if !ok {
		t.Fatal("orchestration context has no deadline")
	}
	remaining := time.Until(deadline)
	if remaining < 99*time.Minute || remaining > 101*time.Minute {
		t.Fatalf("deadline leaves %s, want 100 minutes", remaining)
	}
}

func TestAppendFeedbackBoundsModelVisibleDiagnostics(t *testing.T) {
	var b strings.Builder
	appendFeedback(&b, strings.Repeat("x", maxFeedbackBytes*2))
	if b.Len() > maxFeedbackBytes {
		t.Fatalf("feedback length = %d, max %d", b.Len(), maxFeedbackBytes)
	}
}

func TestWriteRejectsPackageThatDoesNotFitDirectory(t *testing.T) {
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "tetris"), 0o755); err != nil {
		t.Fatal(err)
	}
	frozen := "package tetris\n\nimport \"testing\"\n\nfunc TestStep(t *testing.T) { t.Log(1) }\n"
	if err := os.WriteFile(filepath.Join(workspace, "tetris", "step_01_test.go"), []byte(frozen), 0o600); err != nil {
		t.Fatal(err)
	}
	write := func(name, pkg string) error {
		raw, _ := json.Marshal(map[string]any{"path": name,
			"content": "package " + pkg + "\n\nimport \"testing\"\n\nfunc TestGame(t *testing.T) { t.Log(1) }\n"})
		_, _, err := normalizeMCPToolParams("write_file", raw, workspace, []string{"tetris"}, nil, "", false, true)
		return err
	}

	if err := write("tetris/game_test.go", "game"); err == nil || !strings.Contains(err.Error(), `"tetris/game/game_test.go"`) {
		t.Fatalf("expected package mismatch with a suggested path, got %v", err)
	}
	for name, pkg := range map[string]string{"tetris/game_test.go": "tetris_test", "tetris/game/game_test.go": "game"} {
		if err := write(name, pkg); err != nil {
			t.Errorf("write %s as package %s: %v", name, pkg, err)
		}
	}
}

func TestExecutorKeepsDeclarationsFromEarlierSteps(t *testing.T) {
	workspace := t.TempDir()
	srv, err := mcpserver.New(workspace, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "rpn"), 0o755); err != nil {
		t.Fatal(err)
	}
	earlier := map[string]string{
		"rpn/core.go":      "package rpn\n\nimport \"errors\"\n\n// Stack holds operands.\ntype Stack struct{ items []int }\n\n// Pop takes the top item.\nfunc (s *Stack) Pop() (int, error) {\n\treturn 0, errors.New(\"empty\")\n}\n\nfunc helper() {}\n",
		"rpn/core_test.go": "package rpn\n\nimport \"testing\"\n\nfunc TestStack(t *testing.T) { t.Log(Stack{}) }\n",
	}
	executor := &localMCPExecutor{server: srv, workspaceDir: workspace, autoOverwrite: true, earlierFiles: earlier}
	write := func(name, content string) string {
		t.Helper()
		args, _ := json.Marshal(map[string]any{"path": name, "content": content})
		if _, err := executor.ExecuteTool(context.Background(), "coreutils_write_file", string(args)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	// Each rewrite drops what the previous step built.
	code := write("rpn/core.go", "package rpn\n\nfunc Eval() int { return 0 }\n")
	for _, want := range []string{"func Eval()", "type Stack struct", "func (s *Stack) Pop()", `"errors"`} {
		if !strings.Contains(code, want) {
			t.Errorf("core.go missing %q:\n%s", want, code)
		}
	}
	if strings.Contains(code, "helper") {
		t.Errorf("unexported helper should stay removed:\n%s", code)
	}
	tests := write("rpn/core_test.go", "package rpn\n\nimport \"testing\"\n\nfunc TestEval(t *testing.T) { t.Log(Eval()) }\n")
	if !strings.Contains(tests, "func TestEval(") || !strings.Contains(tests, "func TestStack(") {
		t.Errorf("core_test.go should hold both tests:\n%s", tests)
	}

	// Writing the same file again must not count as a fix.
	same, _ := json.Marshal(map[string]any{"path": "rpn/core.go", "content": code})
	_, err = executor.ExecuteTool(context.Background(), "coreutils_write_file", string(same))
	if err == nil || !strings.Contains(err.Error(), "changed nothing") {
		t.Fatalf("expected unchanged write to be rejected, got %v", err)
	}
	write("rpn/core.go", strings.Replace(code, "return 0 }", "return 1 }", 1))
}

func TestExecutorReplacesStubMethodsButKeepsStubTypes(t *testing.T) {
	workspace := t.TempDir()
	srv, err := mcpserver.New(workspace, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	stubs := map[string]string{
		"tetris/core/game.go":  "package core\n\ntype Game struct{ x int }\n",
		"tetris/core/rules.go": "package core\n\n// MoveLeft is a stub.\nfunc (g *Game) MoveLeft() bool {\n\treturn true\n}\n\nfunc (g *Game) MoveRight() bool {\n\treturn true\n}\n",
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "tetris", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range stubs {
		if err := os.WriteFile(filepath.Join(workspace, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	original := stubs["tetris/core/rules.go"]
	executor := &localMCPExecutor{server: srv, workspaceDir: workspace, autoOverwrite: true, stubFiles: stubs}
	write := func(name, content string) error {
		args, _ := json.Marshal(map[string]any{"path": name, "content": content})
		_, err := executor.ExecuteTool(context.Background(), "coreutils_write_file", string(args))
		return err
	}

	// A redeclared type is still rejected, and the methods removed for that write come back.
	err = write("tetris/core/board.go", "package core\n\ntype Game struct{}\n\nfunc (g *Game) MoveLeft() bool { return false }\n")
	if err == nil || !strings.Contains(err.Error(), "already") && !strings.Contains(err.Error(), "redeclares") {
		t.Fatalf("expected duplicate type rejection, got %v", err)
	}
	if got := read("tetris/core/rules.go"); got != original {
		t.Fatalf("stub not restored:\n%s", got)
	}

	if err := write("tetris/core/game.go", "package core\n\ntype Game struct{ x int }\n\nfunc (g *Game) MoveLeft() bool { return g.x > 0 }\n"); err != nil {
		t.Fatalf("write consolidating a stub method failed: %v", err)
	}
	if got := read("tetris/core/rules.go"); strings.Contains(got, "MoveLeft") || !strings.Contains(got, "MoveRight") {
		t.Fatalf("expected only MoveLeft removed:\n%s", got)
	}
}

func TestLocalMCPExecutorNormalizesWorkspacePrefixAndCreatesParents(t *testing.T) {
	workspace := t.TempDir()
	srv, err := mcpserver.New(workspace, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	exec := &localMCPExecutor{server: srv, workspaceDir: workspace}

	args, _ := json.Marshal(map[string]any{
		"path":    "workspace/tetris/cmd/tetris/main_test.go",
		"content": "package main\n\nimport \"testing\"\n\nfunc TestMain(t *testing.T) { t.Helper() }\n",
	})
	out, err := exec.ExecuteTool(context.Background(), "coreutils_write_file", string(args))
	if err != nil {
		t.Fatalf("ExecuteTool failed: %v", err)
	}
	if strings.Contains(out, `"success":false`) {
		t.Fatalf("expected normalized write_file to succeed, got %s", out)
	}
	if _, err := os.Stat(filepath.Join(workspace, "tetris", "cmd", "tetris", "main_test.go")); err != nil {
		t.Fatalf("expected file to be written under workspace: %v", err)
	}

	escapeArgs, _ := json.Marshal(map[string]any{
		"path":    "workspace/../escape.go",
		"content": "package escape\n",
	})
	escapeOut, err := exec.ExecuteTool(context.Background(), "coreutils_write_file", string(escapeArgs))
	if err != nil {
		t.Fatalf("ExecuteTool error: %v", err)
	}
	if !strings.Contains(escapeOut, "workspace_violation") && !strings.Contains(escapeOut, "escapes") {
		t.Fatalf("expected traversal to be rejected, got %s", escapeOut)
	}

	scoped := &localMCPExecutor{
		server:           srv,
		workspaceDir:     workspace,
		allowedWriteDirs: []string{"tetris/src/game"},
		frozenPaths:      map[string]bool{"tetris/src/game/frozen_test.go": true},
		suggestedFile:    "tetris/src/game/step_01_test.go",
		requireGoTest:    true,
		autoOverwrite:    true,
	}
	outsideArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game_test.go",
		"content": "package src\n",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(outsideArgs)); err == nil || !strings.Contains(err.Error(), "tetris/src/game/step_01_test.go") {
		t.Fatalf("expected out-of-scope write_file to be rejected with hint, got err=%v", err)
	}
	outsideMkdirArgs, _ := json.Marshal(map[string]any{
		"path": "tetris/src/collision",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_mkdir", string(outsideMkdirArgs)); err == nil || !strings.Contains(err.Error(), "tetris/src/game") {
		t.Fatalf("expected out-of-scope mkdir to be rejected, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "tetris", "src", "collision")); !os.IsNotExist(err) {
		t.Fatalf("expected rejected mkdir not to create directory, stat err=%v", err)
	}
	frozenWriteArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/frozen_test.go",
		"content": "package game\n\nimport \"testing\"\n\nfunc TestFrozen(t *testing.T) { t.Helper() }\n",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(frozenWriteArgs)); err == nil || !strings.Contains(err.Error(), "frozen acceptance test") {
		t.Fatalf("expected write_file to frozen test to be rejected, got err=%v", err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "tetris", "src", "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	insideMkdirArgs, _ := json.Marshal(map[string]any{
		"path": "tetris/src/game/internal",
	})
	if out, err := scoped.ExecuteTool(context.Background(), "coreutils_mkdir", string(insideMkdirArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("expected in-scope mkdir to succeed, got out=%s err=%v", out, err)
	}
	stubArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/step_01_test.go",
		"content": "package game\n\nimport \"testing\"\n\nfunc TestStub(t *testing.T) {\n\t// TODO\n}\n",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(stubArgs)); err == nil || !strings.Contains(err.Error(), "contains no runnable Go test") {
		t.Fatalf("expected comments-only test stub to be rejected in write_file, got err=%v", err)
	}
	validArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/step_01_test.go",
		"content": "package game\n\nimport \"testing\"\n\nfunc TestMove(t *testing.T) {\n\tt.Helper()\n}\n",
	})
	for attempt := 0; attempt < 2; attempt++ {
		out, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(validArgs))
		if err != nil || strings.Contains(out, `"success":false`) {
			t.Fatalf("expected valid Go test write attempt %d to succeed with autoOverwrite, got out=%s err=%v", attempt+1, out, err)
		}
	}
	unusedImportArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/step_01_test.go",
		"content": "package game\n\nimport (\n\t\"os\"\n\t\"strings\"\n\t\"testing\"\n)\n\nfunc TestNormalized(t *testing.T) {\n\tif !strings.Contains(\"tetris\", \"tet\") {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
	})
	if out, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(unusedImportArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("expected Go test with unused stdlib import to be auto-normalized and accepted, got out=%s err=%v", out, err)
	}
	written, err := os.ReadFile(filepath.Join(workspace, "tetris", "src", "game", "step_01_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), `"os"`) {
		t.Fatalf("expected written test to have unused os import removed, got:\n%s", string(written))
	}

	unusedVarArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/step_01_test.go",
		"content": "package game\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestLayout(t *testing.T) {\n\tinfo, err := os.Stat(\"README.md\")\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n",
	})
	if out, err := scoped.ExecuteTool(context.Background(), "coreutils_write_file", string(unusedVarArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("expected Go test with unused local var to be auto-cleaned and accepted, got out=%s err=%v", out, err)
	}
	cleanedTest, err := os.ReadFile(filepath.Join(workspace, "tetris", "src", "game", "step_01_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cleanedTest), "_, err := os.Stat") {
		t.Fatalf("expected unused info variable to be blanked to _, got:\n%s", string(cleanedTest))
	}

	fileLikeMkdirArgs, _ := json.Marshal(map[string]any{
		"path": "tetris/src/game/board.go",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_mkdir", string(fileLikeMkdirArgs)); err == nil || !strings.Contains(err.Error(), "looks like a file path") {
		t.Fatalf("expected file-like mkdir path to be rejected, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "tetris", "src", "game", "board.go")); !os.IsNotExist(err) {
		t.Fatalf("expected rejected file-like mkdir not to create directory, stat err=%v", err)
	}

	// Defense-in-depth: write_file with autoOverwrite replaces an empty directory at the target path,
	// while still failing when the directory is non-empty.
	execScoped := &localMCPExecutor{
		server:           srv,
		workspaceDir:     workspace,
		allowedWriteDirs: []string{"tetris/src/game"},
		autoOverwrite:    true,
	}
	emptyDir := filepath.Join(workspace, "tetris", "src", "game", "Makefile")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	overwriteEmptyDirArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/Makefile",
		"content": "all:\n\tgo test ./...\n",
	})
	if out, err := execScoped.ExecuteTool(context.Background(), "coreutils_write_file", string(overwriteEmptyDirArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("expected write_file to replace empty directory, got out=%s err=%v", out, err)
	}
	nonEmptyDir := filepath.Join(workspace, "tetris", "src", "game", "nonempty")
	if err := os.MkdirAll(nonEmptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nonEmptyDir, "keep.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	overwriteNonEmptyDirArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/nonempty",
		"content": "nope\n",
	})
	if out, err := execScoped.ExecuteTool(context.Background(), "coreutils_write_file", string(overwriteNonEmptyDirArgs)); err != nil || !strings.Contains(out, "path is a directory") {
		t.Fatalf("expected write_file on non-empty directory to fail, got out=%s err=%v", out, err)
	}

	// Executor write_file rejects invalid Go syntax immediately and auto-formats valid Go files.
	badGoArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/bad.go",
		"content": "package game\nfunc Broken( {\n",
	})
	if _, err := execScoped.ExecuteTool(context.Background(), "coreutils_write_file", string(badGoArgs)); err == nil || !strings.Contains(err.Error(), "invalid Go source") {
		t.Fatalf("expected invalid Go syntax to be rejected on write_file, got err=%v", err)
	}
	unformattedGoArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/src/game/good.go",
		"content": "package game\nfunc Good() int {\nreturn 1\n}\n",
	})
	if out, err := execScoped.ExecuteTool(context.Background(), "coreutils_write_file", string(unformattedGoArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("expected valid Go file to succeed, got out=%s err=%v", out, err)
	}
	goodBytes, err := os.ReadFile(filepath.Join(workspace, "tetris", "src", "game", "good.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goodBytes), "\treturn 1") {
		t.Fatalf("expected Go file to be auto-gofmt formatted, got:\n%s", string(goodBytes))
	}

	// edit_file and go_cleanup cannot modify frozen tests.
	frozenEditArgs, _ := json.Marshal(map[string]any{
		"path":     "tetris/src/game/frozen_test.go",
		"old_text": "a",
		"new_text": "b",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_edit_file", string(frozenEditArgs)); err == nil || !strings.Contains(err.Error(), "frozen acceptance test") {
		t.Fatalf("expected edit_file on frozen test to be rejected, got err=%v", err)
	}
	frozenCleanupArgs, _ := json.Marshal(map[string]any{
		"path": "tetris/src/game/frozen_test.go",
	})
	if _, err := scoped.ExecuteTool(context.Background(), "coreutils_go_cleanup", string(frozenCleanupArgs)); err == nil || !strings.Contains(err.Error(), "frozen acceptance test") {
		t.Fatalf("expected go_cleanup on frozen test to be rejected, got err=%v", err)
	}
}

func TestBuildGoTestFuncDockerArgsEnforcesSandboxAndValidation(t *testing.T) {
	args, err := buildGoTestFuncDockerArgs("1000:1000", "candidate", "ghcr.io/groovy-sky/gossoon-verifier:latest", "tetris/game", "TestMoveLeft")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--network=none", "--read-only", "--cap-drop=ALL", ":/src:ro", "test -v -count=1 -run ^TestMoveLeft$ ./workspace/tetris/game"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("docker args missing %q:\n%s", want, joined)
		}
	}
	if _, err := buildGoTestFuncDockerArgs("1000:1000", "candidate", "ghcr.io/groovy-sky/gossoon-verifier:latest", "../escape", "TestMoveLeft"); err == nil {
		t.Fatal("expected traversal package path to be rejected")
	}
	if _, err := buildGoTestFuncDockerArgs("1000:1000", "candidate", "ghcr.io/groovy-sky/gossoon-verifier:latest", "tetris/game", "TestFoo|TestBar"); err == nil {
		t.Fatal("expected regex metacharacters in test_name to be rejected")
	}
}

func TestOption1PromptDeduplicationAndFeedbackCompression(t *testing.T) {
	task := contracts.Task{
		TaskID:         "tetris",
		Requirements:   []string{"Build board", "Add CLI"},
		SourceRevision: "abc",
	}
	contract := contracts.Contract{
		SchemaVersion: 2,
		TaskID:        "tetris",
		Steps:         []contracts.Step{{ID: 1, Summary: "Board", EditablePaths: []string{"workspace/tetris"}, CheckIDs: []string{"go-test"}}},
		TestFiles: []contracts.TestFile{
			{Path: "workspace/tetris/step_01_test.go", Step: 1, CommandID: "go-test", Content: "SECRET_LARGE_TEST_BODY_STEP_1"},
			{Path: "workspace/tetris/step_02_test.go", Step: 2, CommandID: "go-test", Content: "SECRET_LARGE_TEST_BODY_STEP_2"},
		},
	}
	doerJSON, err := marshalDoerInput(task, contract)
	if err != nil {
		t.Fatal(err)
	}
	text := string(doerJSON)
	if strings.Contains(text, "SECRET_LARGE_TEST_BODY") || strings.Contains(text, `"requirements"`) {
		t.Fatalf("marshalDoerInput should omit duplicate task requirements and test contents:\n%s", text)
	}
	if !strings.Contains(text, "workspace/tetris/step_01_test.go") {
		t.Fatalf("marshalDoerInput should retain test file paths:\n%s", text)
	}

	rawGoTest := "ok  \tgithub.com/groovy-sky/gossoon/cmd/gossoon\t0.290s\tcoverage: 56.7% of statements\n" +
		"\tgithub.com/groovy-sky/gossoon/cmd/skeleton\t\tcoverage: 0.0% of statements\n" +
		"?   \tgithub.com/groovy-sky/gossoon/internal/mcpproto\t[no test files]\n" +
		"# github.com/groovy-sky/gossoon/workspace/tetris\n" +
		"workspace/tetris/step_01_test.go:10:2: declared and not used: info\n" +
		"FAIL\tgithub.com/groovy-sky/gossoon/workspace/tetris [build failed]\n"
	compressed := compressCheckOutput("go-test", rawGoTest)
	if strings.Contains(compressed, "cmd/gossoon") || strings.Contains(compressed, "cmd/skeleton") || strings.Contains(compressed, "[no test files]") {
		t.Fatalf("compressCheckOutput did not strip passing/no-test lines:\n%s", compressed)
	}
	if !strings.Contains(compressed, "declared and not used: info") || !strings.Contains(compressed, "FAIL\t") {
		t.Fatalf("compressCheckOutput dropped failure details:\n%s", compressed)
	}

	sameVet := "# github.com/groovy-sky/gossoon/workspace/tetris\nvet: workspace/tetris/step_01_test.go:10:2: declared and not used: info\n"
	if !isRedundantGoVetOutput(compressed, sameVet) {
		t.Fatalf("expected duplicate go-vet output to be detected as redundant")
	}
	uniqueVet := "# github.com/groovy-sky/gossoon/workspace/tetris\nworkspace/tetris/board.go:42: fmt.Printf format %d has arg s of wrong type string\n"
	if isRedundantGoVetOutput(compressed, uniqueVet) {
		t.Fatalf("expected unique go-vet warning not to be marked redundant")
	}
}

func TestExecutorAutoCleanupOnWriteAndEditAndCachedGoTestFunc(t *testing.T) {
	workspace := t.TempDir()
	srv, err := mcpserver.New(workspace, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	exec := &localMCPExecutor{
		server:           srv,
		workspaceDir:     workspace,
		candidateRoot:    workspace,
		verifierImage:    "ghcr.io/groovy-sky/gossoon-verifier:latest",
		allowedWriteDirs: []string{"tetris"},
		autoOverwrite:    true,
	}

	// write_file auto-cleans unused imports and unused local vars in executor .go files.
	writeArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/board.go",
		"content": "package tetris\n\nimport \"os\"\n\nfunc Size() int {\nunused := 99\nreturn 10\n}\n",
	})
	if out, err := exec.ExecuteTool(context.Background(), "coreutils_write_file", string(writeArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("write_file failed: out=%s err=%v", out, err)
	}
	written, err := os.ReadFile(filepath.Join(workspace, "tetris", "board.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "unused") || strings.Contains(string(written), `"os"`) {
		t.Fatalf("expected write_file to auto-clean unused var/import, got:\n%s", string(written))
	}

	// edit_file also auto-cleans unused local vars introduced by targeted edits.
	editArgs, _ := json.Marshal(map[string]any{
		"path":     "tetris/board.go",
		"old_text": "return 10",
		"new_text": "dead := 1\nreturn 20",
	})
	if out, err := exec.ExecuteTool(context.Background(), "coreutils_edit_file", string(editArgs)); err != nil || strings.Contains(out, `"success":false`) {
		t.Fatalf("edit_file failed: out=%s err=%v", out, err)
	}
	edited, err := os.ReadFile(filepath.Join(workspace, "tetris", "board.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(edited), "dead") || !strings.Contains(string(edited), "\treturn 20") {
		t.Fatalf("expected edit_file to auto-clean unused var and format, got:\n%s", string(edited))
	}

	// Repeated go_test_func with unchanged mutationSeq returns cached result without invoking docker.
	exec.lastTestRuns = map[string]cachedTestRun{
		"tetris::TestBoard": {mutationSeq: exec.mutationSeq, passed: true, output: "PASS\n"},
	}
	testArgs, _ := json.Marshal(map[string]any{"package": "tetris", "test_name": "TestBoard"})
	cachedOut, err := exec.ExecuteTool(context.Background(), "coreutils_go_test_func", string(testArgs))
	if err != nil {
		t.Fatalf("cached go_test_func failed: %v", err)
	}
	if !strings.Contains(cachedOut, `"cached":true`) || !strings.Contains(cachedOut, `"success":true`) {
		t.Fatalf("expected cached pass response, got: %s", cachedOut)
	}
}

func TestTryRecoverFencedGoTestCleansNormalizesAndValidates(t *testing.T) {
	workspace := t.TempDir()
	msgs := []inference.Message{
		{
			Role: "assistant",
			Content: "Here is the test:\n```go\npackage tetris\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestLayout(t *testing.T) {\n\tinfo, err := os.Stat(\"/workspace/tetris/game\")\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n```\n",
		},
	}
	ok, err := tryRecoverFencedGoTest(workspace, "tetris/step_01_test.go", msgs)
	if err != nil || !ok {
		t.Fatalf("expected recovery to succeed, ok=%t err=%v", ok, err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "tetris", "step_01_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `_, err := os.Stat("game")`) {
		t.Fatalf("expected recovered test to blank unused var and normalize /workspace/tetris/game -> game, got:\n%s", got)
	}

	// Large rejected test whose syntax error is past the 4 KiB cutoff must include the failing line window.
	var big strings.Builder
	big.WriteString("package gamecore\n\nimport \"testing\"\n\nfunc TestBig(t *testing.T) {\n")
	for i := 0; i < 160; i++ {
		big.WriteString("\t// padding line to push the syntax error past the 4 KiB feedback budget\n")
	}
	big.WriteString("\tfunc collision() {}\n}\n")
	snippet := formatRejectedGoTestForRetry(big.String(), "tetris/gamecore/step_02_test.go:166:6: expected '(', found collision")
	if !strings.Contains(snippet, "166: \tfunc collision() {}") || !strings.Contains(snippet, "1: package gamecore") {
		t.Fatalf("expected retry snippet to include header and failing line 166, got:\n%s", snippet)
	}

	specPrompt := buildPlannerTestSpecPrompt(
		"## Assigned Step\nnumber: 3",
		[]byte(`{"schema_version":1}`),
		"package game\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {\n\tt.Fatalf(\"boom\")\n}\n",
		errors.New("rendered Go test failed validation: line 6: bad call"),
	)
	if !strings.Contains(specPrompt, "## Previous Rendered Go Test") || !strings.Contains(specPrompt, "6: \tt.Fatalf(\"boom\")") {
		t.Fatalf("expected buildPlannerTestSpecPrompt to include numbered rendered Go test, got:\n%s", specPrompt)
	}
}

func TestCheckStepCoverage(t *testing.T) {
	log := strings.Join([]string{
		"\tgithub.com/groovy-sky/gossoon/workspace/tetris/cmd/tetris\t\tcoverage: 0.0% of statements",
		"ok  \tgithub.com/groovy-sky/gossoon/workspace/tetris\t0.005s\tcoverage: 72.3% of statements",
		"ok  \tgithub.com/groovy-sky/gossoon/workspace/other\t(cached)\tcoverage: 0.0% of statements",
	}, "\n")
	if got := checkStepCoverage(log, []string{"workspace/tetris"}, 30.0); got != "" {
		t.Fatalf("expected passing coverage (untested subpackage and unrelated pkg ignored), got: %s", got)
	}

	lowLog := strings.Join([]string{
		"ok  \tgithub.com/groovy-sky/gossoon/workspace/tetris/cmd/tetris\t(cached)\tcoverage: 0.0% of statements",
		"ok  \tgithub.com/groovy-sky/gossoon/workspace/tetris\t0.005s\tcoverage: 80.0% of statements",
	}, "\n")
	got := checkStepCoverage(lowLog, []string{"workspace/tetris/cmd/tetris"}, 30.0)
	if !strings.Contains(got, "workspace/tetris/cmd/tetris (0.0%)") || !strings.Contains(got, "30.0%") {
		t.Fatalf("expected low coverage feedback for cmd/tetris, got: %q", got)
	}

	// Backward compatibility: logs without -cover output do not fail.
	noCoverLog := "ok  \tgithub.com/groovy-sky/gossoon/workspace/tetris\t0.005s\n"
	if got := checkStepCoverage(noCoverLog, []string{"workspace/tetris"}, 30.0); got != "" {
		t.Fatalf("expected empty feedback when -cover output is absent, got: %s", got)
	}
}

func TestMaterializePlannedFilesAndCmdMainStub(t *testing.T) {
	root := t.TempDir()
	// 1. Explicit planned_files creates both impl and test stubs, skipping frozen paths.
	step := contracts.Step{
		ID:            1,
		EditablePaths: []string{"workspace/demo/core"},
		PlannedFiles: []string{
			"workspace/demo/core/engine.go",
			"workspace/demo/core/engine_test.go",
			"workspace/demo/core/frozen_test.go",
		},
	}
	frozen := map[string]string{"workspace/demo/core/frozen_test.go": "pkg"}
	impls, tests, err := materializePlannedFiles(root, step, frozen)
	if err != nil {
		t.Fatal(err)
	}
	if len(impls) != 1 || impls[0] != "workspace/demo/core/engine.go" {
		t.Fatalf("impls = %v, want [workspace/demo/core/engine.go]", impls)
	}
	if len(tests) != 1 || tests[0] != "workspace/demo/core/engine_test.go" {
		t.Fatalf("tests = %v, want [workspace/demo/core/engine_test.go]", tests)
	}
	if data, err := os.ReadFile(filepath.Join(root, "workspace/demo/core/engine.go")); err != nil || string(data) != "package core\n" {
		t.Fatalf("engine.go = %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace/demo/core/frozen_test.go")); !os.IsNotExist(err) {
		t.Fatalf("expected frozen file to be skipped")
	}

	// 2. Empty cmd/<app> step automatically gets a testable main.go with run(args, in, out, errOut).
	cmdStep := contracts.Step{
		ID:            2,
		EditablePaths: []string{"workspace/demo/cmd/demo"},
	}
	cmdImpls, cmdTests, err := materializePlannedFiles(root, cmdStep, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmdImpls) != 1 || cmdImpls[0] != "workspace/demo/cmd/demo/main.go" || len(cmdTests) != 0 {
		t.Fatalf("cmd impls=%v tests=%v", cmdImpls, cmdTests)
	}
	mainData, err := os.ReadFile(filepath.Join(root, "workspace/demo/cmd/demo/main.go"))
	if err != nil || !strings.Contains(string(mainData), "func run(args []string, in io.Reader, out, errOut io.Writer) error") {
		t.Fatalf("expected testable run() stub in main.go, got:\n%s (err=%v)", mainData, err)
	}
}


func TestResolveMiddleArtifactDirAndSnapshotsEqual(t *testing.T) {
	base := t.TempDir()

	// Empty run-guid preserves the base artifacts directory directly.
	dir, err := resolveMiddleArtifactDir(base, "", "work", "task-1")
	if err != nil || dir != base {
		t.Fatalf("empty run-guid: got dir=%q err=%v", dir, err)
	}

	// Valid GUID creates runs/<guid>/ and run-manifest.json.
	guid := "a1b2c3d4-e5f6-4789-abcd-ef0123456789"
	dir, err = resolveMiddleArtifactDir(base, guid, "work", "task-1")
	if err != nil {
		t.Fatalf("valid run-guid failed: %v", err)
	}
	expected := filepath.Join(base, "runs", guid)
	if dir != expected {
		t.Fatalf("expected %q, got %q", expected, dir)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(expected, "run-manifest.json"))
	if err != nil || !strings.Contains(string(manifestBytes), guid) {
		t.Fatalf("expected run-manifest.json with guid, err=%v content=%s", err, string(manifestBytes))
	}

	// Path traversal or invalid characters are rejected.
	for _, bad := range []string{"../escape", "a/b", "..", "has space"} {
		if _, err := resolveMiddleArtifactDir(base, bad, "work", "task-1"); err == nil {
			t.Fatalf("expected invalid run-guid %q to fail", bad)
		}
	}

	// Snapshot equality detects identical vs changed workspaces.
	a := map[string]string{"workspace/tetris/a.go": "hash1"}
	b := map[string]string{"workspace/tetris/a.go": "hash1"}
	c := map[string]string{"workspace/tetris/a.go": "hash2"}
	if !workspaceSnapshotsEqual(a, b) {
		t.Fatalf("expected identical snapshots to be equal")
	}
	if workspaceSnapshotsEqual(a, c) {
		t.Fatalf("expected different snapshots not to be equal")
	}

	// Feedback normalization ignores go test timing jitter.
	fb1 := "ok\tgithub.com/groovy-sky/gossoon/tests\t1.283s\n--- FAIL: TestDir (0.00s)\nFAIL\tgithub.com/groovy-sky/gossoon/workspace/tetris\t0.002s"
	fb2 := "ok\tgithub.com/groovy-sky/gossoon/tests\t1.544s\n--- FAIL: TestDir (0.01s)\nFAIL\tgithub.com/groovy-sky/gossoon/workspace/tetris\t0.005s"
	if normalizeFeedbackForComparison(fb1) != normalizeFeedbackForComparison(fb2) {
		t.Fatalf("expected timing-only differences to normalize equal:\n%s\nvs\n%s",
			normalizeFeedbackForComparison(fb1), normalizeFeedbackForComparison(fb2))
	}

	// Step acceptance test formatting includes only the requested step's test files.
	formatted := formatStepAcceptanceTests(1, []contracts.TestFile{
		{Path: "workspace/tetris/step_01_test.go", Content: "package tetris\n", Step: 1},
		{Path: "workspace/tetris/step_02_test.go", Content: "package tetris\n", Step: 2},
	})
	if !strings.Contains(formatted, "workspace/tetris/step_01_test.go") || strings.Contains(formatted, "step_02_test.go") {
		t.Fatalf("unexpected formatted step acceptance tests: %q", formatted)
	}
}

func writeTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func modelResponse(content, finishReason string, toolCalls []any) map[string]any {
	message := map[string]any{"role": "assistant", "content": content}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
		delete(message, "content")
	}
	return map[string]any{
		"choices": []any{map[string]any{
			"finish_reason": finishReason,
			"message":       message,
		}},
		"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 20},
	}
}

func TestStepTestFileName(t *testing.T) {
	const guid = "3f2a9c1e-8b7d-4a6f-9e0d-1c2b3a4d5e6f"
	got, err := stepTestFileName(1, "issue-11", guid)
	if err != nil {
		t.Fatalf("stepTestFileName: %v", err)
	}
	if want := "step_01_issue-11_" + guid + "_test.go"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	other, err := stepTestFileName(1, "issue-12", guid)
	if err != nil || other == got {
		t.Errorf("different issues must produce different names: %q, %v", other, err)
	}
	if got, err := stepTestFileName(2, "issue-11", ""); err != nil || got != "step_02_issue-11_test.go" {
		t.Errorf("without job guid got %q, %v", got, err)
	}
	if _, err := stepTestFileName(1, "issue-11", "../evil"); err == nil {
		t.Error("expected invalid job guid to be rejected")
	}
}

func TestWriteFileRejectsDuplicateDecls(t *testing.T) {
	ws := t.TempDir()
	pkgDir := filepath.Join(ws, "tetris", "game")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "board.go"), []byte("package game\n\ntype Board struct{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dupSelfArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/game/board.go",
		"content": "package game\n\ntype Board struct{}\n\ntype Board struct{}\n",
	})
	if _, _, err := normalizeMCPToolParams("write_file", dupSelfArgs, ws, []string{"tetris/game"}, nil, "", false, true); err == nil || !strings.Contains(err.Error(), "duplicate Go declaration") {
		t.Fatalf("expected intra-file duplicate declaration to be rejected, got err=%v", err)
	}

	dupSiblingArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/game/tetromino.go",
		"content": "package game\n\ntype Board struct{}\n",
	})
	if _, _, err := normalizeMCPToolParams("write_file", dupSiblingArgs, ws, []string{"tetris/game"}, nil, "", false, true); err == nil || !strings.Contains(err.Error(), "already defined in board.go") {
		t.Fatalf("expected sibling duplicate declaration to be rejected, got err=%v", err)
	}

	dupInTestArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/game/board_test.go",
		"content": "package game\n\ntype Board struct{}\n",
	})
	if _, _, err := normalizeMCPToolParams("write_file", dupInTestArgs, ws, []string{"tetris/game"}, nil, "", false, true); err == nil || !strings.Contains(err.Error(), "do NOT redeclare package types/functions inside a *_test.go file") {
		t.Fatalf("expected tailored *_test.go duplicate error, got err=%v", err)
	}

	nestedTestDirArgs, _ := json.Marshal(map[string]any{
		"path":    "tetris/game/test/board_test.go",
		"content": "package game\n\nimport \"testing\"\n\nfunc TestBoard(t *testing.T) { t.Helper() }\n",
	})
	if _, _, err := normalizeMCPToolParams("write_file", nestedTestDirArgs, ws, []string{"tetris/game"}, nil, "", false, true); err == nil || !strings.Contains(err.Error(), `write it to "tetris/game/board_test.go" instead`) {
		t.Fatalf("expected nested test/ directory *_test.go to be rejected, got err=%v", err)
	}
}

func TestMaterializeLayoutSatisfiesLayoutOnlyStep(t *testing.T) {
	testPath := "workspace/tetris/step_01_test.go"
	source, err := contracts.RenderStepTest(contracts.StepTestSpec{SchemaVersion: 1, Summary: "layout", Tests: []contracts.TestCaseSpec{{
		Name: "TestLayout", Kind: "fs", Dirs: []string{"core", "cmd/tetris"},
		Files: []contracts.FileCheck{{Path: "README.md", Contains: []string{"Tetris game logic", "standard library only"}}},
	}}}, testPath, "tetris")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	pkg := filepath.Join(root, "workspace", "tetris")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"go.mod": "module example.com/layout\n\ngo 1.24\n", testPath: source} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	done, err := materializeLayout(root, 1, "Create the layout", []contracts.TestFile{{Path: testPath, Content: source, Step: 1}})
	if err != nil || !done {
		t.Fatalf("done=%v err=%v", done, err)
	}
	cmd := exec.Command("go", "test", "./workspace/tetris")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("layout does not satisfy its frozen test: %v\n%s", err, out)
	}
	// With nothing left to create, the model must run so the step still changes something.
	if done, err := materializeLayout(root, 1, "Create the layout", []contracts.TestFile{{Path: testPath, Content: source, Step: 1}}); err != nil || done {
		t.Fatalf("second run: done=%v err=%v", done, err)
	}
}

func TestNormalizeWriteFileAddsWorkspaceImport(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "tetris", "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "tetris", "core", "game.go"), []byte("package core\n\nfunc NewGame() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]any{"path": "tetris/cmd/tetris/main.go", "content": "package main\n\nfunc main() { core.NewGame() }\n"})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := normalizeMCPToolParams("write_file", args, ws, []string{"tetris/cmd/tetris"}, nil, "", false, true)
	if err != nil || !strings.Contains(string(got), `github.com/groovy-sky/gossoon/workspace/tetris/core`) {
		t.Fatalf("expected workspace import, err=%v args=%s", err, got)
	}
}
