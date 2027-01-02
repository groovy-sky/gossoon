package contracts

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/jsonschema"
)

func TestRenderStepTestFSNormalizesPathsAndValidates(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify tetris directory layout and README",
		Tests: []TestCaseSpec{
			{
				Name: "TestDirectoryStructure",
				Kind: "fs",
				Dirs: []string{"tetris/game", "workspace/tetris/cmd/tetris"},
				Files: []FileCheck{
					{Path: "workspace/tetris/README.md", Contains: []string{"go run", "--help"}},
				},
			},
		},
	}

	got, err := RenderStepTest(spec, "workspace/tetris/step_01_test.go", "tetris")
	if err != nil {
		t.Fatalf("RenderStepTest failed: %v", err)
	}
	for _, want := range []string{
		`package tetris`,
		`"game"`,
		`"cmd/tetris"`,
		`os.ReadFile("README.md")`,
		`containsPhrase(string(data1), want)`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered test missing %q:\n%s", want, got)
		}
	}
}

func TestRenderStepTestCLIStripsShellQuotes(t *testing.T) {
	got, err := RenderStepTest(StepTestSpec{SchemaVersion: 1, Summary: "eval", Tests: []TestCaseSpec{{
		Name: "TestCLI", Kind: "cli",
		CLICases: []CLICaseSpec{{Name: "eval", Args: []string{`"3 4 +"`, `'*'`, `say "hi"`, `"a" "b"`}}},
	}}}, "workspace/rpn/cmd/rpn/step_03_test.go", "main")
	if err != nil {
		t.Fatal(err)
	}
	want := `exec.Command("go", "run", ".", "3 4 +", "*", "say \"hi\"", "\"a\" \"b\"")`
	if !strings.Contains(got, want) {
		t.Fatalf("rendered test missing %s:\n%s", want, got)
	}
}

func TestRenderStepTestCLIEnforcesMainPackageAndOsExec(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify CLI --help and unknown flag handling",
		Tests: []TestCaseSpec{
			{
				Name: "TestCLIFlags",
				Kind: "cli",
				CLICases: []CLICaseSpec{
					{Name: "help", Args: []string{"--help"}, WantContains: []string{"Usage"}},
					{Name: "unknown flag", Args: []string{"--invalid"}, WantNonZeroExit: true},
				},
			},
		},
	}

	// Even if caller passes "tetris", cmd/<app> must render package main.
	got, err := RenderStepTest(spec, "workspace/tetris/cmd/tetris/step_06_test.go", "tetris")
	if err != nil {
		t.Fatalf("RenderStepTest failed: %v", err)
	}
	for _, want := range []string{
		`package main`,
		`"os/exec"`,
		`exec.Command("go", "run", ".", "--help")`,
		`exec.Command("go", "run", ".", "--invalid")`,
		`expected non-zero exit status`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered CLI test missing %q:\n%s", want, got)
		}
	}

	// Non-main packages cannot run `go run .` and must reject kind "cli".
	if _, err := RenderStepTest(spec, "workspace/tetris/step_01_test.go", "tetris"); err == nil || !strings.Contains(err.Error(), `only valid when package_name is "main"`) {
		t.Fatalf("expected cli test in non-main package to be rejected, got err=%v", err)
	}
}

func TestRenderStepTestUnitAutoImportsAndRejectsPlaceholders(t *testing.T) {
	validSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify board dimensions",
		Tests: []TestCaseSpec{
			{
				Name: "TestBoardDimensions",
				Kind: "unit",
				Body: `b := NewBoard(10, 20)
if b.Width() != 10 || b.Height() != 20 {
	t.Fatalf("got %dx%d, want 10x20", b.Width(), b.Height())
}`,
			},
		},
	}
	got, err := RenderStepTest(validSpec, "workspace/tetris/game/step_02_test.go", "game")
	if err != nil {
		t.Fatalf("RenderStepTest unit failed: %v", err)
	}
	if !strings.Contains(got, "package game") || !strings.Contains(got, "func TestBoardDimensions(t *testing.T)") {
		t.Fatalf("unexpected rendered unit test:\n%s", got)
	}

	placeholder := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Placeholder test",
		Tests: []TestCaseSpec{
			{
				Name: "TestPlaceholder",
				Kind: "unit",
				Body: "if false {\n\tt.Fatal(\"not implemented\")\n}",
			},
		},
	}
	if _, err := RenderStepTest(placeholder, "workspace/tetris/game/step_02_test.go", "game"); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("expected placeholder test to be rejected, got err=%v", err)
	}

	noAssertions := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "No assertions",
		Tests: []TestCaseSpec{
			{
				Name: "TestNoAssert",
				Kind: "unit",
				Body: "_ = NewBoard(10, 20)",
			},
		},
	}
	if _, err := RenderStepTest(noAssertions, "workspace/tetris/game/step_02_test.go", "game"); err == nil || !strings.Contains(err.Error(), "no assertions") {
		t.Fatalf("expected test without assertions to be rejected, got err=%v", err)
	}
}

func TestRenderStepTestUnitRejectsShadowingTestParamAndPreservesRenderedOnValidationErr(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{
			name: "short_decl",
			body: "b := NewBoard()\nt := new(Tetromino)\nspawnTetromino(b, t)\nif t.x != 3 {\n\tt.Errorf(\"got %d\", t.x)\n}",
		},
		{
			name: "var_decl",
			body: "var t Tetromino\nif t.X != 0 {\n\tt.Errorf(\"got %d\", t.X)\n}",
		},
		{
			name: "range_var",
			body: "for _, t := range pieces() {\n\tif t == nil {\n\t\tt.Fatal(\"nil\")\n\t}\n}",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := StepTestSpec{
				SchemaVersion: 1,
				Summary:       "Shadow t",
				Tests:         []TestCaseSpec{{Name: "TestShadow", Kind: "unit", Body: tc.body}},
			}
			_, err := RenderStepTest(spec, "workspace/tetris/game/step_03_test.go", "game")
			if err == nil || !strings.Contains(err.Error(), `conflicts with the "t *testing.T" parameter`) {
				t.Fatalf("expected test-param shadowing error, got err=%v", err)
			}
		})
	}

	subtestSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Subtest using t *testing.T",
		Tests: []TestCaseSpec{
			{
				Name: "TestSubtest",
				Kind: "unit",
				Body: "t.Run(\"spawn\", func(t *testing.T) {\n\tp := NewTetromino()\n\tif p == nil {\n\t\tt.Fatal(\"nil piece\")\n\t}\n})",
			},
		},
	}
	if _, err := RenderStepTest(subtestSpec, "workspace/tetris/game/step_03_test.go", "game"); err != nil {
		t.Fatalf("expected t.Run subtest with func(t *testing.T) to pass, got err=%v", err)
	}

	unusedVarSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Unused local var is auto-cleaned",
		Tests: []TestCaseSpec{
			{
				Name: "TestUnused",
				Kind: "unit",
				Body: "unused := 1\nb := NewBoard()\nif b == nil {\n\tt.Fatal(\"nil\")\n}",
			},
		},
	}
	cleanedSrc, err := RenderStepTest(unusedVarSpec, "workspace/tetris/game/step_03_test.go", "game")
	if err != nil {
		t.Fatalf("expected unused local var to be auto-cleaned, got err=%v", err)
	}
	if strings.Contains(cleanedSrc, "unused :=") {
		t.Fatalf("expected unused var to be removed, got:\n%s", cleanedSrc)
	}

	undeclaredAssignSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Undeclared LHS assignment preserves rendered source",
		Tests: []TestCaseSpec{
			{
				Name: "TestUndeclared",
				Kind: "unit",
				Body: "missing = 1\nb := NewBoard()\nif b == nil {\n\tt.Fatal(\"nil\")\n}",
			},
		},
	}
	rendered, err := RenderStepTest(undeclaredAssignSpec, "workspace/tetris/game/step_03_test.go", "game")
	if err == nil || !strings.Contains(err.Error(), `undefined local variable "missing"`) {
		t.Fatalf("expected undeclared local variable validation error, got err=%v", err)
	}
	if !strings.Contains(rendered, "missing = 1") {
		t.Fatalf("expected RenderStepTest to return rendered Go source on validation error, got %q", rendered)
	}

	illegalRuneSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Auto-normalize multi-char single-quoted literal",
		Tests: []TestCaseSpec{
			{
				Name: "TestControlHandling",
				Kind: "unit",
				Body: "g := NewGame()\ng.HandleInput('\\x1b[C')\ng.HandleInput('q')\nif g == nil {\n\tt.Fatal(\"nil\")\n}",
			},
		},
	}
	normalizedSrc, err := RenderStepTest(illegalRuneSpec, "workspace/tetris/cmd/tetris/step_06_test.go", "main")
	if err != nil {
		t.Fatalf("expected multi-char single-quoted literal to be auto-normalized, got err=%v", err)
	}
	if !strings.Contains(normalizedSrc, `g.HandleInput("\x1b[C")`) || !strings.Contains(normalizedSrc, `g.HandleInput('q')`) {
		t.Fatalf("expected '\\x1b[C' -> \"\\x1b[C\" while preserving valid rune 'q', got:\n%s", normalizedSrc)
	}

	wrappedFileSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Auto-unwrap accidental full Go file in unit body",
		Tests: []TestCaseSpec{
			{
				Name: "TestControlHandling",
				Kind: "unit",
				Body: "package controls\n\nimport \"testing\"\n\nfunc TestControlHandling(t *testing.T) {\n\tg := NewGame()\n\tif g == nil {\n\t\tt.Fatal(\"nil\")\n\t}\n}",
			},
		},
	}
	unwrappedSrc, err := RenderStepTest(wrappedFileSpec, "workspace/tetris/controls/step_07_test.go", "controls")
	if err != nil {
		t.Fatalf("expected wrapped Go file in unit body to be auto-unwrapped, got err=%v", err)
	}
	if strings.Count(unwrappedSrc, "package controls") != 1 || strings.Count(unwrappedSrc, "func TestControlHandling") != 1 {
		t.Fatalf("expected single package and TestControlHandling after unwrapping, got:\n%s", unwrappedSrc)
	}
}

func TestRenderStepTestPkgEndToEnd(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify core package implementation and unit tests",
		Tests: []TestCaseSpec{
			{
				Name:                "TestCoreContract",
				Kind:                "pkg",
				MinGoFiles:          1,
				MinTestFuncs:        2,
				RequireTestPatterns: []string{"init", "move"},
			},
		},
	}
	rendered, err := RenderStepTest(spec, "workspace/app/core/step_02_test.go", "core")
	if err != nil {
		t.Fatalf("RenderStepTest(pkg) failed: %v", err)
	}

	tmpMod := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpMod, "go.mod"), []byte("module example.com/pkgtest\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(tmpMod, "core")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "step_02_test.go"), []byte(rendered), 0o600); err != nil {
		t.Fatal(err)
	}

	runGoTest := func() (string, error) {
		cmd := exec.Command("go", "test", "./core")
		cmd.Dir = tmpMod
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// 1. Empty package must fail.
	if out, err := runGoTest(); err == nil {
		t.Fatalf("expected empty package to fail pkg contract test; output:\n%s", out)
	}

	// 2. Impl + placeholder test must fail.
	if err := os.WriteFile(filepath.Join(pkgDir, "core.go"), []byte("package core\n\nfunc Value() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	placeholderTest := "package core\n\nimport \"testing\"\n\nfunc TestInit(t *testing.T) {\n\tif false {\n\t\tt.Fatal(\"stub\")\n\t}\n}\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "core_test.go"), []byte(placeholderTest), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runGoTest(); err == nil ||
		!strings.Contains(out, "found 0 runnable non-frozen Test*") ||
		!strings.Contains(out, "skipped empty/assertion-less tests: [TestInit]") ||
		!strings.Contains(out, "each Test* function must call t.Error") {
		t.Fatalf("expected placeholder test to be ignored and reported with assertion guidance; err=%v output:\n%s", err, out)
	}

	// 3. Real tests covering both patterns (func name + t.Run subtest) must pass.
	realTests := `package core

import "testing"

func TestInitState(t *testing.T) {
	if Value() != 1 {
		t.Fatalf("got %d, want 1", Value())
	}
}

func TestBehavior(t *testing.T) {
	t.Run("move bounds", func(t *testing.T) {
		if Value() == 0 {
			t.Error("unexpected zero")
		}
	})
}
`
	if err := os.WriteFile(filepath.Join(pkgDir, "core_test.go"), []byte(realTests), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runGoTest(); err != nil {
		t.Fatalf("expected valid implementation + unit tests to pass pkg contract test; err=%v output:\n%s", err, out)
	}

	// 4. The same code and tests in a subdirectory of the step directory also count.
	if err := os.Mkdir(filepath.Join(pkgDir, "engine"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"core.go", "core_test.go"} {
		if err := os.Rename(filepath.Join(pkgDir, name), filepath.Join(pkgDir, "engine", name)); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := runGoTest(); err != nil {
		t.Fatalf("expected implementation and tests in a subdirectory to count; err=%v output:\n%s", err, out)
	}
}

func TestRenderedProseCheckIgnoresCaseAndWordOrder(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify README",
		Tests: []TestCaseSpec{{
			Name:  "TestLayout",
			Kind:  "fs",
			Files: []FileCheck{{Path: "README.md", Contains: []string{"Tetris game logic", "standard library only"}}},
		}},
	}
	rendered, err := RenderStepTest(spec, "workspace/tetris/step_01_test.go", "tetris")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/prose\n\ngo 1.24\n")
	write("step_01_test.go", rendered)
	runGoTest := func() (string, error) {
		cmd := exec.Command("go", "test", "-count=1", ".")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// Wording a model produced for these two requirements.
	write("README.md", "# Tetris Game Logic\n\nImplemented using only the Go standard library.\n")
	if out, err := runGoTest(); err != nil {
		t.Fatalf("expected paraphrased README to pass: %v\n%s", err, out)
	}

	write("README.md", "# Tetris Game Logic\n\nUses the standard library.\nOnly a demo.\n")
	if out, err := runGoTest(); err == nil || !strings.Contains(out, `missing expected text "standard library only"`) {
		t.Fatalf("expected words split across lines to fail: %v\n%s", err, out)
	}
}

func TestPruneGuessedGoChecks(t *testing.T) {
	scaffold := Scaffold{Files: []ScaffoldFile{
		{Path: "workspace/tetris/core/game.go", Content: "package core\n\ntype Game struct{}\n"},
	}}
	spec := StepTestSpec{Tests: []TestCaseSpec{
		{Kind: "fs", Dirs: []string{"core"}, Files: []FileCheck{
			{Path: "render.go", Contains: []string{"ansi.Cyan"}},
			{Path: "core/game.go", Contains: []string{"type Game struct", "type Board struct"}},
			{Path: "README.md", Contains: []string{"ANSI"}},
		}},
		{Kind: "fs", Files: []FileCheck{{Path: "render.go"}}},
	}}

	PruneGuessedGoChecks(&spec, scaffold, "workspace/tetris")

	want := []FileCheck{
		{Path: "core/game.go", Contains: []string{"type Game struct"}},
		{Path: "README.md", Contains: []string{"ANSI"}},
	}
	if !reflect.DeepEqual(spec.Tests[0].Files, want) {
		t.Fatalf("files = %+v, want %+v", spec.Tests[0].Files, want)
	}
	if got := spec.Tests[1]; got.Kind != "pkg" || got.MinGoFiles != 1 || got.MinTestFuncs != 1 {
		t.Fatalf("emptied test = %+v, want a pkg test", got)
	}
}

func TestLayoutFromTestOnlyAcceptsFoldersAndDocs(t *testing.T) {
	render := func(path string) string {
		t.Helper()
		got, err := RenderStepTest(StepTestSpec{SchemaVersion: 1, Summary: "layout", Tests: []TestCaseSpec{{
			Name: "TestLayout", Kind: "fs", Dirs: []string{"core"},
			Files: []FileCheck{{Path: path, Contains: []string{"game logic"}}},
		}}}, "workspace/tetris/step_01_test.go", "tetris")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	layout, ok := LayoutFromTest(render("README.md"))
	want := Layout{Dirs: []string{"core"}, Docs: []FileCheck{{Path: "README.md", Contains: []string{"game logic"}}}}
	if !ok || !reflect.DeepEqual(layout, want) {
		t.Fatalf("layout = %+v ok=%v, want %+v", layout, ok, want)
	}
	for _, path := range []string{"core/game.go", "../outside.md"} {
		if _, ok := LayoutFromTest(render(path)); ok {
			t.Fatalf("test checking %q must be left to the model", path)
		}
	}
}

func TestNormalizeSpecPathStripsPackageDirSuffix(t *testing.T) {
	for _, tc := range []struct{ raw, pkgDir, want string }{
		{"core", "tetris/core", "."},
		{"core/board.go", "tetris/core", "board.go"},
		{"cmd/tetris", "tetris/cmd/tetris", "."},
		{"core", "tetris", "core"},
		{"corelib", "tetris/core", "corelib"},
	} {
		if got := normalizeSpecPath(tc.raw, tc.pkgDir); got != tc.want {
			t.Errorf("normalizeSpecPath(%q, %q) = %q, want %q", tc.raw, tc.pkgDir, got, tc.want)
		}
	}
}

func TestPruneOtherStepPaths(t *testing.T) {
	draft := Draft{Steps: []DraftStep{
		{EditablePath: "workspace/tetris/core"},
		{EditablePath: "workspace/tetris/cmd/tetris"},
	}}
	spec := StepTestSpec{Tests: []TestCaseSpec{
		{Name: "TestLayout", Kind: "fs", Dirs: []string{"core", "cmd", "cmd/tetris"},
			Files: []FileCheck{{Path: "cmd/tetris/main.go"}, {Path: "board.go"}}},
		{Name: "TestElsewhere", Kind: "fs", Dirs: []string{"workspace/tetris/cmd/tetris"}},
	}}

	PruneOtherStepPaths(&spec, draft, "workspace/tetris/core")

	if len(spec.Tests) != 1 || !slices.Equal(spec.Tests[0].Dirs, []string{"core"}) ||
		len(spec.Tests[0].Files) != 1 || spec.Tests[0].Files[0].Path != "board.go" {
		t.Fatalf("tests = %+v", spec.Tests)
	}
}

func TestSuffixTestNamesPreventsCrossStepCollisions(t *testing.T) {
	longName := "Test" + strings.Repeat("A", 61) // 65 chars (schema max)
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Suffix test",
		Tests: []TestCaseSpec{
			{Name: "TestCoreContract", Kind: "pkg"},
			{Name: "TestAlready_Step04", Kind: "pkg"},
			{Name: longName, Kind: "pkg"},
			{Name: "notATest", Kind: "pkg"},
		},
	}
	SuffixTestNames(&spec, 4)
	if got := spec.Tests[0].Name; got != "TestCoreContract_Step04" {
		t.Fatalf("test 0 name = %q, want TestCoreContract_Step04", got)
	}
	if got := spec.Tests[1].Name; got != "TestAlready_Step04" {
		t.Fatalf("already-suffixed name was double-suffixed: %q", got)
	}
	if got := spec.Tests[2].Name; len(got) != 65 || !strings.HasSuffix(got, "_Step04") || !validTestFuncNameRe.MatchString(got) {
		t.Fatalf("long name not safely truncated to schema max: %q (len=%d)", got, len(got))
	}
	if got := spec.Tests[3].Name; got != "notATest" {
		t.Fatalf("invalid test name should not be mutated: %q", got)
	}
}

func TestStepTestSpecSchemaAcceptsUnitAndPkgKinds(t *testing.T) {
	schemaPath := filepath.Clean(filepath.Join("..", "..", "schemas", "step-test-spec.schema.json"))
	schemaBytes, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatal(err)
	}
	unitJSON := json.RawMessage(`{"schema_version":1,"summary":"unit","tests":[{"name":"TestX","kind":"unit","body":"t.Fatal(\"x\")"}]}`)
	if _, err := jsonschema.ValidateRaw(schema, unitJSON); err != nil {
		t.Fatalf("expected valid unit spec to pass schema, got: %v", err)
	}
	emptyBodyJSON := json.RawMessage(`{"schema_version":1,"summary":"unit","tests":[{"name":"TestX","kind":"unit","body":""}]}`)
	if _, err := jsonschema.ValidateRaw(schema, emptyBodyJSON); err == nil {
		t.Fatal("expected empty unit body to be rejected by schema")
	}
	pkgJSON := json.RawMessage(`{"schema_version":1,"summary":"pkg","tests":[{"name":"TestCore","kind":"pkg","min_go_files":1,"min_test_funcs":2,"require_test_patterns":["init"]}]}`)
	if _, err := jsonschema.ValidateRaw(schema, pkgJSON); err != nil {
		t.Fatalf("expected valid pkg spec to pass schema, got: %v", err)
	}
	tooManyTests := json.RawMessage(`{"schema_version":1,"summary":"pkg","tests":[{"name":"TestCore","kind":"pkg","min_go_files":1,"min_test_funcs":8}]}`)
	if _, err := jsonschema.ValidateRaw(schema, tooManyTests); err == nil {
		t.Fatal("expected min_test_funcs > 6 to be rejected by schema")
	}
}

func TestRenderStepTestPkgNormalizesMultiWordPatterns(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Multi-word pattern normalization",
		Tests: []TestCaseSpec{
			{
				Name:                "TestCore_Step02",
				Kind:                "pkg",
				MinGoFiles:          1,
				MinTestFuncs:        2,
				RequireTestPatterns: []string{"line clear", "game-over"},
			},
		},
	}
	rendered, err := RenderStepTest(spec, "workspace/app/core/step_02_test.go", "core")
	if err != nil {
		t.Fatalf("RenderStepTest failed: %v", err)
	}
	tmpMod := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpMod, "go.mod"), []byte("module example.com/normtest\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pkgDir := filepath.Join(tmpMod, "core")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "step_02_test.go"), []byte(rendered), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "core.go"), []byte("package core\n\nfunc OK() bool { return true }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unitTests := "package core\n\nimport \"testing\"\n\nfunc TestLineClear(t *testing.T) { if !OK() { t.Fatal(\"fail\") } }\nfunc TestGameOver(t *testing.T) { if !OK() { t.Fatal(\"fail\") } }\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "core_test.go"), []byte(unitTests), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./core")
	cmd.Dir = tmpMod
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("expected TestLineClear/TestGameOver to match multi-word patterns; err=%v output:\n%s", err, out)
	}
}

func TestRenderFSTestRejectsPackageLocalGoMod(t *testing.T) {
	for _, bad := range []string{"go.mod", "./go.mod", "workspace/gotestaudit/go.mod", "go.sum"} {
		_, err := RenderStepTest(StepTestSpec{
			SchemaVersion: 1,
			Summary:       "Verify layout",
			Tests: []TestCaseSpec{{
				Name: "TestFilesystemLayout_Step01",
				Kind: "fs",
				Files: []FileCheck{{
					Path:     bad,
					Contains: []string{"module"},
				}},
			}},
		}, "workspace/gotestaudit/step_01_test.go", "gotestaudit")
		if err == nil || !strings.Contains(err.Error(), "must not assert package-local") {
			t.Fatalf("path %q: expected rejection for package-local module file, got err=%v", bad, err)
		}
	}
}


