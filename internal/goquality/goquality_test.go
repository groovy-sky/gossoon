package goquality

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutlineFileExtractsMetricsAndFlagsOversizedFunctions(t *testing.T) {
	var body strings.Builder
	body.WriteString("package demo\n\ntype Board struct{ W, H int }\n\nfunc Small(x int) int {\n\tif x > 0 {\n\t\treturn x\n\t}\n\treturn 0\n}\n\nfunc Big(x int) int {\n")
	for i := 0; i < 55; i++ {
		body.WriteString("\tx++\n")
	}
	body.WriteString("\treturn x\n}\n")

	outline, err := OutlineFile("demo/board.go", body.String())
	if err != nil {
		t.Fatal(err)
	}
	if outline.Package != "demo" || len(outline.Types) != 1 || outline.Types[0].Name != "Board" {
		t.Fatalf("unexpected outline metadata: %+v", outline)
	}
	if len(outline.Functions) != 2 {
		t.Fatalf("got %d functions, want 2", len(outline.Functions))
	}
	if outline.Functions[0].Oversized || outline.Functions[0].Complexity != 2 {
		t.Fatalf("unexpected Small metrics: %+v", outline.Functions[0])
	}
	if !outline.Functions[1].Oversized || outline.Functions[1].Lines <= MaxFuncLines {
		t.Fatalf("expected Big to be flagged oversized: %+v", outline.Functions[1])
	}
	formatted := FormatOutline([]FileOutline{outline})
	if !strings.Contains(formatted, "[SPLIT:") {
		t.Fatalf("expected SPLIT warning in formatted outline:\n%s", formatted)
	}
}

func TestCleanupSourceRemovesUnusedVarsImportsAndFormats(t *testing.T) {
	src := `package demo

import (
"fmt"
"os"
)

func Run() error {
unusedPure := 42
var deadVar string
info, err := os.Stat("README.md")
if err != nil {
return err
}
for i, v := range []string{"a", "b"} {
if v == "" {
return os.ErrInvalid
}
}
return nil
}
`
	res, err := CleanupSource("demo/run.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed || !res.Formatted || !res.ImportsFixed {
		t.Fatalf("expected changed/formatted/imports_fixed, got %+v", res)
	}
	if len(res.RemovedVars) < 4 {
		t.Fatalf("expected at least 4 removed vars, got %v", res.RemovedVars)
	}
	if strings.Contains(res.Content, "unusedPure") || strings.Contains(res.Content, "deadVar") || strings.Contains(res.Content, `"fmt"`) {
		t.Fatalf("cleanup left unused code behind:\n%s", res.Content)
	}
	if !strings.Contains(res.Content, "_, err := os.Stat") || !strings.Contains(res.Content, "for _, v := range") {
		t.Fatalf("cleanup did not blank multi-assign/range unused vars:\n%s", res.Content)
	}
	if len(res.RemainingIssues) != 0 {
		t.Fatalf("expected clean output after cleanup, got issues: %v\n%s", res.RemainingIssues, res.Content)
	}
}

func TestCleanupSourcePreservesSideEffectCallWhenBlanking(t *testing.T) {
	src := `package demo

func helper() int { return 1 }

func Run() {
	x := helper()
}
`
	res, err := CleanupSource("demo/run.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Content, "_ = helper()") {
		t.Fatalf("expected side-effect call to be preserved as _ = helper(), got:\n%s", res.Content)
	}
	if len(res.RemainingIssues) != 0 {
		t.Fatalf("unexpected remaining issues: %v", res.RemainingIssues)
	}
}

func TestCleanupSourceFixesSingleErrorAssignForTwoValueStdlibCall(t *testing.T) {
	src := `package tetris

import (
	"os"
	"testing"
)

func TestPackageStructure(t *testing.T) {
	if err := os.Stat("game"); err != nil {
		t.Fatal(err)
	}
	err := os.Stat("cmd")
	if err != nil {
		t.Fatal(err)
	}
}
`
	res, err := CleanupSource("tetris/step_01_test.go", src)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Changed {
		t.Fatal("expected CleanupSource to report change")
	}
	if !strings.Contains(res.Content, `if _, err := os.Stat("game"); err != nil`) ||
		!strings.Contains(res.Content, `_, err := os.Stat("cmd")`) {
		t.Fatalf("expected single-LHS os.Stat assignments to become _, err := os.Stat(...), got:\n%s", res.Content)
	}
}

func TestCheckSourceReportsIssuesAndWarnings(t *testing.T) {
	src := `package demo
import "os"
func Run() {
x := 1
}
`
	report := CheckSource("demo/run.go", src)
	if report.Clean {
		t.Fatalf("expected dirty report, got %+v", report)
	}
	joined := strings.Join(report.Issues, "\n")
	if !strings.Contains(joined, `unused import "os"`) || !strings.Contains(joined, `declared and not used: "x"`) {
		t.Fatalf("unexpected issues: %v", report.Issues)
	}
	if len(report.Warnings) == 0 {
		t.Fatalf("expected formatting warning, got none")
	}
}

func TestCheckPackageDuplicateDeclsDetectsIntraFileAndSiblingConflicts(t *testing.T) {
	dupSameFile := `package game

type Board struct{}

func NewBoard() *Board { return &Board{} }

type Board struct{}
`
	if err := CheckPackageDuplicateDecls("tetris/game/board.go", dupSameFile, ""); err == nil || !strings.Contains(err.Error(), "Board redeclared in this file") {
		t.Fatalf("expected intra-file duplicate Board to be rejected, got err=%v", err)
	}
	report := CheckSource("tetris/game/board.go", dupSameFile)
	if report.Clean || !strings.Contains(strings.Join(report.Issues, "\n"), "Board redeclared in this file") {
		t.Fatalf("expected CheckSource to flag duplicate Board, got %+v", report)
	}

	dir := t.TempDir()
	boardSrc := "package game\n\ntype Board struct{}\n\nfunc (b *Board) Width() int { return 10 }\n"
	if err := os.WriteFile(filepath.Join(dir, "board.go"), []byte(boardSrc), 0o600); err != nil {
		t.Fatal(err)
	}

	// Overwriting board.go itself must succeed.
	if err := CheckPackageDuplicateDecls("tetris/game/board.go", boardSrc, dir); err != nil {
		t.Fatalf("overwriting same file should not conflict with itself, got err=%v", err)
	}

	// Redeclaring Board in a sibling file in the same package must fail.
	siblingConflict := "package game\n\ntype Board struct{ H int }\n"
	if err := CheckPackageDuplicateDecls("tetris/game/tetromino.go", siblingConflict, dir); err == nil || !strings.Contains(err.Error(), "already defined in board.go") {
		t.Fatalf("expected sibling duplicate Board to be rejected, got err=%v", err)
	}

	// Declaring a distinct type in a sibling file must succeed.
	siblingOK := "package game\n\ntype Tetromino struct{ Kind string }\n"
	if err := CheckPackageDuplicateDecls("tetris/game/tetromino.go", siblingOK, dir); err != nil {
		t.Fatalf("distinct sibling declaration should pass, got err=%v", err)
	}
}

func TestAddLocalImports(t *testing.T) {
	root := t.TempDir()
	for rel, content := range map[string]string{
		"tetris/core/game.go":         "package core\n\nfunc NewGame() {}\n",
		"other/render/render.go":      "package render\n\nfunc Draw() {}\n",
		"tetris/cmd/tetris/config.go": "package main\n\nvar settings struct{ Name string }\n",
	} {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add := func(source string) (string, bool) {
		return AddLocalImports(root, "tetris/cmd/tetris/main.go", "example.com/ws", source)
	}

	got, changed := add("package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println()\n\tcore.NewGame()\n}\n")
	if !changed || !strings.Contains(got, `import "example.com/ws/tetris/core"`) {
		t.Fatalf("expected core import, changed=%v:\n%s", changed, got)
	}
	// A sibling path without the module prefix is completed; others are left alone.
	got, changed = add("package main\n\nimport (\n\t\"fmt\"\n\t\"tetris/core\"\n\t\"other/render\"\n)\n\nfunc main() {\n\tfmt.Println()\n\tcore.NewGame()\n\trender.Draw()\n}\n")
	if !changed || !strings.Contains(got, `"example.com/ws/tetris/core"`) || !strings.Contains(got, `"other/render"`) {
		t.Fatalf("expected completed core path, changed=%v:\n%s", changed, got)
	}
	// Another project's package, a sibling variable and a local variable are not imports.
	source := "package main\n\nfunc main() {\n\trender.Draw()\n\t_ = settings.Name\n\tcore := struct{ X int }{}\n\t_ = core.X\n}\n"
	if got, changed := add(source); changed {
		t.Fatalf("unexpected import:\n%s", got)
	}
}

func TestRepairMissingParens(t *testing.T) {
	broken := "package main\n\nfunc help() {\n\tfmt.Println(\"Usage: tetris [flags]\"\n\tfmt.Println(len(\"x\")\n}\n"
	want := "package main\n\nfunc help() {\n\tfmt.Println(\"Usage: tetris [flags]\")\n\tfmt.Println(len(\"x\"))\n}\n"
	if got, ok := RepairMissingParens(broken); !ok || got != want {
		t.Fatalf("ok=%v got:\n%s", ok, got)
	}
	// Valid code and errors a single ")" cannot fix are left to the caller.
	for _, source := range []string{want, "package main\n\nfunc main() {\n\tprintln(1,\n\t\t2\n\t)\n}\n"} {
		if got, ok := RepairMissingParens(source); ok {
			t.Fatalf("unexpected repair of %q:\n%s", source, got)
		}
	}
}

func TestStripDuplicateTestFuncs(t *testing.T) {
	dir := t.TempDir()
	existing := "package audit\n\nimport \"testing\"\n\nfunc TestExisting(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(dir, "audit_test.go"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	incoming := "package audit\n\nimport \"testing\"\n\n// dup doc\nfunc TestExisting(t *testing.T) {}\n\nfunc TestNewOne(t *testing.T) {\n\tt.Log(\"ok\")\n}\n"
	got, dropped := StripDuplicateTestFuncs("audit/extra_test.go", incoming, dir)
	if len(dropped) != 1 || dropped[0] != "TestExisting" {
		t.Fatalf("dropped=%v, want [TestExisting]", dropped)
	}
	if strings.Contains(got, "TestExisting") || !strings.Contains(got, "TestNewOne") {
		t.Fatalf("unexpected stripped test file:\n%s", got)
	}

	// If every declaration in the file is a duplicate, leave it untouched so duplicate-decl check rejects it.
	onlyDup := "package audit\n\nimport \"testing\"\n\nfunc TestExisting(t *testing.T) {}\n"
	if got, dropped := StripDuplicateTestFuncs("audit/extra_test.go", onlyDup, dir); len(dropped) != 0 || got != onlyDup {
		t.Fatalf("expected all-duplicate file to be left untouched, dropped=%v got:\n%s", dropped, got)
	}
}

func TestLocalImportsAndExportedAPI(t *testing.T) {
	// LocalImports uses ImportsOnly so syntax errors in function bodies still work.
	brokenBody := `package main

import (
	"fmt"
	"example.com/ws/demo/core"
	"example.com/ws/demo/model"
)

func main() { fmt.Println(
`
	deps := LocalImports("demo/cmd/demo/main.go", brokenBody, "example.com/ws")
	if len(deps) != 2 || deps[0] != "demo/core" || deps[1] != "demo/model" {
		t.Fatalf("LocalImports = %v, want [demo/core demo/model]", deps)
	}

	src := `package core

const PlayerX = "X"
const hiddenConst = "h"

type Board struct {
	Cells [9]string
	turn  int
}

type helper struct{}

func NewBoard() *Board {
	return &Board{turn: 1}
}

func (b *Board) Win() (string, bool) {
	return b.Cells[0], true
}

func (b *Board) internalReset() {}
`
	api, err := ExportedAPI("core/board.go", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`package core`, `PlayerX`, `type Board struct`, `Cells [9]string`, `func NewBoard() *Board`, `func (b *Board) Win() (string, bool)`} {
		if !strings.Contains(api, want) {
			t.Fatalf("ExportedAPI missing %q:\n%s", want, api)
		}
	}
	for _, unwanted := range []string{`hiddenConst`, `turn`, `helper`, `return &Board`, `internalReset`} {
		if strings.Contains(api, unwanted) {
			t.Fatalf("ExportedAPI leaked %q:\n%s", unwanted, api)
		}
	}
}


