package contracts

import (
	"context"
	"os"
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
