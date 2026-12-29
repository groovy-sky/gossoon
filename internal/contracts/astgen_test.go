package contracts

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaterializeScaffoldExtractAPIAndCompileCheckTests(t *testing.T) {
	scaffoldRoot := t.TempDir()
	workspaceRoot := t.TempDir()

	draft := Draft{
		SchemaVersion: 1,
		Steps: []DraftStep{
			{Summary: "Core logic", EditablePath: "workspace/demo/core", RequirementIDs: []string{"R1"}},
			{Summary: "CLI", EditablePath: "workspace/demo/cmd/demo", RequirementIDs: []string{"R2"}},
		},
	}
	scaffold := Scaffold{
		SchemaVersion: 1,
		Files: []ScaffoldFile{
			{
				Path: "workspace/demo/core/board.go",
				Content: `package core

type Board struct {
	Width  int
	Height int
}

func NewBoard(width, height int) *Board {
	return &Board{Width: width, Height: height}
}

func (b *Board) InBounds(x, y int) bool {
	return false
}
`,
			},
			{
				Path:    "workspace/demo/cmd/demo/main.go",
				Content: "package main\n\nfunc main() {}\n",
			},
		},
	}

	if err := MaterializeAndValidateScaffold(context.Background(), &scaffold, draft, scaffoldRoot); err != nil {
		t.Fatalf("MaterializeAndValidateScaffold failed: %v", err)
	}

	api, err := ExtractPackageAPI(filepath.Join(scaffoldRoot, "demo", "core"))
	if err != nil {
		t.Fatalf("ExtractPackageAPI failed: %v", err)
	}
	summary := api.FormatSummary()
	for _, want := range []string{
		"package core",
		"type Board struct",
		"func NewBoard(width, height int) *Board",
		"func (b *Board) InBounds(x, y int) bool",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("API summary missing %q:\n%s", want, summary)
		}
	}

	skeleton, err := GenerateTestSkeleton(api)
	if err != nil {
		t.Fatalf("GenerateTestSkeleton failed: %v", err)
	}
	for _, want := range []string{"func TestNewBoard(t *testing.T)", "func TestBoard_InBounds(t *testing.T)"} {
		if !strings.Contains(skeleton, want) {
			t.Fatalf("generated skeleton missing %q:\n%s", want, skeleton)
		}
	}

	// Matching test compiles cleanly with go test -c.
	testDir := filepath.Join(workspaceRoot, "demo", "core")
	if err := os.MkdirAll(testDir, 0o755); err != nil {
		t.Fatal(err)
	}
	goodTest := `package core

import "testing"

func TestBoardBounds(t *testing.T) {
	b := NewBoard(10, 20)
	if !b.InBounds(0, 0) {
		t.Fatal("expected in bounds")
	}
}
`
	if err := os.WriteFile(filepath.Join(testDir, "step_01_test.go"), []byte(goodTest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CompileCheckWorkspace(context.Background(), scaffoldRoot, workspaceRoot, "demo/core", true); err != nil {
		t.Fatalf("expected matching test to compile against scaffold, got err=%v", err)
	}

	// Mismatched arity test is caught by go test -c before freezing.
	badTest := `package core

import "testing"

func TestBoardWrongArity(t *testing.T) {
	b := NewBoard()
	if b == nil {
		t.Fatal("nil")
	}
}
`
	if err := os.WriteFile(filepath.Join(testDir, "step_01_test.go"), []byte(badTest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CompileCheckWorkspace(context.Background(), scaffoldRoot, workspaceRoot, "demo/core", true); err == nil || !strings.Contains(err.Error(), "not enough arguments") {
		t.Fatalf("expected wrong-arity test to fail go test -c, got err=%v", err)
	}
}

func TestMaterializeScaffoldRepairsSlipsButRejectsCompileErrors(t *testing.T) {
	draft := Draft{
		SchemaVersion: 1,
		Steps: []DraftStep{
			{Summary: "Demo", EditablePath: "workspace/demo", RequirementIDs: []string{"R1"}},
		},
	}
	scaffold := Scaffold{SchemaVersion: 1, Files: []ScaffoldFile{
		{Path: "workspace/demo/cmd/demo/main.go", Content: "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"Usage: demo [flags]\"\n\tcore.Run()\n}\n"},
		{Path: "workspace/demo/core/core.go", Content: "package core\n\nfunc Run() {}\n"},
		// Documentation listed as code is dropped, not treated as a syntax error.
		{Path: "workspace/demo/README.md/content.md.go", Content: "# Demo\n"},
	}}
	if err := MaterializeAndValidateScaffold(context.Background(), &scaffold, draft, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if len(scaffold.Files) != 2 {
		t.Fatalf("scaffold files = %d, want the two Go files", len(scaffold.Files))
	}
	if main := scaffold.Files[0].Content; !strings.Contains(main, `[flags]")`) || !strings.Contains(main, "workspace/demo/core") {
		t.Fatalf("expected repaired paren and import:\n%s", main)
	}

	// A broken placeholder body is stubbed rather than sent back to the model. The
	// stubs must not panic, and imports only the old body used must go.
	badBody := Scaffold{SchemaVersion: 1, Files: []ScaffoldFile{
		{Path: "workspace/demo/core/core.go", Content: "package core\n\ntype Game struct{ random interface{ Next() int } }\n\nvar shared = NewGame(nil)\n\nfunc NewGame(source interface{}) *Game {\n\treturn &Game{random: source}\n}\n\nfunc (g *Game) Move() {\n\tx++\n}\n\nfunc Pair() (a, b int, err error) {\n\treturn \"no\"\n}\n"},
		{Path: "workspace/demo/render/render.go", Content: "package render\n\nimport (\n\tf \"fmt\"\n\n\t\"github.com/groovy-sky/gossoon/workspace/demo/core\"\n)\n\nfunc Draw() {\n\tf.Println(core.Missing)\n}\n"},
	}}
	root := t.TempDir()
	if err := MaterializeAndValidateScaffold(context.Background(), &badBody, draft, root); err != nil {
		t.Fatal(err)
	}
	for _, file := range badBody.Files {
		if strings.Contains(file.Content, "panic") || strings.Contains(file.Content, "import") {
			t.Fatalf("unexpected panic or leftover import:\n%s", file.Content)
		}
	}
	// Package initialization calls NewGame, so this fails if a stub panics.
	probe := "package core\n\nimport \"testing\"\n\nfunc TestProbe(t *testing.T) {\n\tif _, _, err := Pair(); err != nil || shared != nil {\n\t\tt.Fatal(\"want zero values\")\n\t}\n}\n"
	for name, content := range map[string]string{"go.mod": "module demo\n\ngo 1.24\n", "demo/core/probe_test.go": probe} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "./demo/core")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stubbed scaffold does not run: %v\n%s", err, out)
	}

	// A broken declaration still fails.
	badSignature := Scaffold{SchemaVersion: 1, Files: []ScaffoldFile{
		{Path: "workspace/demo/core/core.go", Content: "package core\n\nfunc Run(x Missing) {}\n"},
	}}
	err := MaterializeAndValidateScaffold(context.Background(), &badSignature, draft, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "scaffold failed go build") {
		t.Fatalf("expected compile error, got %v", err)
	}
}

func TestMaterializeScaffoldRejectsTestFilesAndBadCmdPackage(t *testing.T) {
	draft := Draft{
		SchemaVersion: 1,
		Steps: []DraftStep{
			{Summary: "CLI", EditablePath: "workspace/demo/cmd/demo", RequirementIDs: []string{"R1"}},
		},
	}
	badCmd := Scaffold{
		SchemaVersion: 1,
		Files:         []ScaffoldFile{{Path: "workspace/demo/cmd/demo/main.go", Content: "package demo\n\nfunc Run() {}\n"}},
	}
	if err := MaterializeAndValidateScaffold(context.Background(), &badCmd, draft, t.TempDir()); err == nil || !strings.Contains(err.Error(), `package main`) {
		t.Fatalf("expected non-main cmd scaffold to fail, got err=%v", err)
	}

	testInScaffold := Scaffold{
		SchemaVersion: 1,
		Files: []ScaffoldFile{
			{Path: "workspace/demo/cmd/demo/main.go", Content: "package main\n\nfunc main() {}\n"},
			{Path: "workspace/demo/cmd/demo/main_test.go", Content: "package main\n\nimport \"testing\"\n\nfunc TestIgnored(t *testing.T) {}\n"},
			{Path: "workspace/demo/cmd/demo/test_main.go", Content: "package main\n\nimport \"testing\"\n\nfunc TestMisnamed(t *testing.T) {}\n"},
		},
	}
	dir := t.TempDir()
	if err := MaterializeAndValidateScaffold(context.Background(), &testInScaffold, draft, dir); err != nil {
		t.Fatalf("expected *_test.go in scaffold to be ignored cleanly, got err=%v", err)
	}
	if len(testInScaffold.Files) != 1 || testInScaffold.Files[0].Path != "workspace/demo/cmd/demo/main.go" {
		t.Fatalf("expected cleaned scaffold to exclude *_test.go, got %+v", testInScaffold.Files)
	}
	if _, err := os.Stat(filepath.Join(dir, "demo", "cmd", "demo", "main_test.go")); !os.IsNotExist(err) {
		t.Fatalf("expected *_test.go not to be materialized into scaffold dir")
	}
}
