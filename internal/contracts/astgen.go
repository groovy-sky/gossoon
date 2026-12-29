package contracts

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/groovy-sky/gossoon/internal/goquality"
)

type Scaffold struct {
	SchemaVersion int            `json:"schema_version"`
	Files         []ScaffoldFile `json:"files"`
}

type ScaffoldFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type PackageAPI struct {
	PackageName string
	Types       []string
	Funcs       []FuncSignature
}

type FuncSignature struct {
	Name       string
	RecvType   string
	Signature  string
	ParamCount int
	HasError   bool
}

// MaterializeAndValidateScaffold validates, cleans, formats, writes, and
// compile-checks a Phase-1 Go API scaffold into scaffoldRoot. On success,
// scaffold.Files is replaced with the cleaned, formatted non-test files.
func MaterializeAndValidateScaffold(ctx context.Context, scaffold *Scaffold, draft Draft, scaffoldRoot string) error {
	if scaffold == nil {
		return fmt.Errorf("scaffold is required")
	}
	if scaffold.SchemaVersion != 1 {
		return fmt.Errorf("unsupported scaffold schema_version %d", scaffold.SchemaVersion)
	}
	if len(scaffold.Files) == 0 {
		return nil
	}

	allowedDirs := make([]string, 0, len(draft.Steps))
	for _, s := range draft.Steps {
		allowedDirs = append(allowedDirs, path.Clean(s.EditablePath))
	}

	seen := make(map[string]bool, len(scaffold.Files))
	cleanedFiles := make([]ScaffoldFile, 0, len(scaffold.Files))
	for i, file := range scaffold.Files {
		clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(file.Path), `\`, "/"))
		if clean != file.Path || !strings.HasPrefix(clean, "workspace/") || !strings.HasSuffix(clean, ".go") {
			return fmt.Errorf("scaffold file %d path %q must be a clean .go path under workspace/", i+1, file.Path)
		}
		if strings.HasSuffix(clean, "_test.go") {
			continue
		}
		// Models also list documentation here under a .go name. It has no package
		// clause, and the scaffold only needs code.
		if !strings.HasPrefix(file.Content, "package ") && !strings.Contains(file.Content, "\npackage ") {
			continue
		}
		if seen[clean] {
			return fmt.Errorf("duplicate scaffold file %q", clean)
		}
		seen[clean] = true
		if !isWithinAnyEditablePath(clean, allowedDirs) {
			return fmt.Errorf("scaffold file %q is outside draft editable paths", clean)
		}

		content := file.Content
		if repaired, ok := goquality.RepairMissingParens(content); ok {
			content = repaired
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, clean, content, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("scaffold file %q has invalid Go syntax: %w", clean, err)
		}
		if path.Base(path.Dir(path.Dir(clean))) == "cmd" && parsed.Name.Name != "main" {
			return fmt.Errorf("scaffold file %q under cmd/ must declare \"package main\", got %q", clean, parsed.Name.Name)
		}
		// Test stubs under other names (test_game.go) would collide with the worker's tests.
		if slices.ContainsFunc(parsed.Imports, func(imp *ast.ImportSpec) bool { return imp.Path.Value == `"testing"` }) {
			continue
		}
		if err := validateImports(parsed); err != nil {
			// Allow CleanupSource to fix missing/unused stdlib imports before failing.
			if cleaned, cleanErr := goquality.CleanupSource(clean, content); cleanErr == nil && cleaned.Changed {
				content = cleaned.Content
			}
		} else if cleaned, cleanErr := goquality.CleanupSource(clean, content); cleanErr == nil && cleaned.Changed {
			content = cleaned.Content
		}
		formatted, err := format.Source([]byte(content))
		if err != nil {
			return fmt.Errorf("format scaffold file %q: %w", clean, err)
		}
		content = string(formatted)

		// Re-check imports (including stdlib-only rule) after cleanup.
		fset2 := token.NewFileSet()
		parsed2, err := parser.ParseFile(fset2, clean, content, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("scaffold file %q invalid after formatting: %w", clean, err)
		}
		if err := validateImports(parsed2); err != nil {
			return fmt.Errorf("scaffold file %q: %w", clean, err)
		}
		cleanedFiles = append(cleanedFiles, ScaffoldFile{Path: clean, Content: content})
	}

	if len(cleanedFiles) == 0 {
		scaffold.Files = nil
		return nil
	}

	// Write files into scaffoldRoot and check package-level duplicate declarations.
	for _, file := range cleanedFiles {
		rel := strings.TrimPrefix(file.Path, "workspace/")
		abs := filepath.Join(scaffoldRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return fmt.Errorf("create scaffold dir for %s: %w", file.Path, err)
		}
		if err := goquality.CheckPackageDuplicateDecls(rel, file.Content, filepath.Dir(abs)); err != nil {
			return fmt.Errorf("scaffold file %q: %w", file.Path, err)
		}
		if err := os.WriteFile(abs, []byte(file.Content), 0o600); err != nil {
			return fmt.Errorf("write scaffold file %s: %w", file.Path, err)
		}
	}

	// Imports of sibling packages can only be added once every file is written.
	for i, file := range cleanedFiles {
		rel := strings.TrimPrefix(file.Path, "workspace/")
		content, ok := goquality.AddLocalImports(scaffoldRoot, rel, WorkspaceImportPrefix, file.Content)
		if !ok {
			continue
		}
		cleanedFiles[i].Content = content
		if err := os.WriteFile(filepath.Join(scaffoldRoot, filepath.FromSlash(rel)), []byte(content), 0o600); err != nil {
			return fmt.Errorf("write scaffold file %s: %w", file.Path, err)
		}
	}

	err := CompileCheckWorkspace(ctx, scaffoldRoot, "", "", false)
	// The model is shown the first error, whose line numbers match what it wrote.
	firstErr := err
	// The compiler stops after a few errors per package, so this can take rounds.
	for round := 0; err != nil && round < 5 && stubFailingBodies(cleanedFiles, err.Error()); round++ {
		for _, file := range cleanedFiles {
			abs := filepath.Join(scaffoldRoot, filepath.FromSlash(strings.TrimPrefix(file.Path, "workspace/")))
			if writeErr := os.WriteFile(abs, []byte(file.Content), 0o600); writeErr != nil {
				return fmt.Errorf("write scaffold file %s: %w", file.Path, writeErr)
			}
		}
		err = CompileCheckWorkspace(ctx, scaffoldRoot, "", "", false)
	}
	if err != nil {
		return fmt.Errorf("scaffold failed go build: %w", firstErr)
	}
	scaffold.Files = cleanedFiles
	return nil
}

func isWithinAnyEditablePath(filePath string, allowedDirs []string) bool {
	for _, dir := range allowedDirs {
		if dir == "workspace" || filePath == dir || strings.HasPrefix(filePath, dir+"/") {
			return true
		}
	}
	return false
}

// ExtractPackageAPI inspects non-test .go files in pkgDir using go/ast and
// returns the exported types and function/method signatures.
func ExtractPackageAPI(pkgDir string) (PackageAPI, error) {
	entries, err := os.ReadDir(pkgDir)
	if err != nil {
		return PackageAPI{}, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	var api PackageAPI
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, parseErr := parser.ParseFile(fset, filepath.Join(pkgDir, name), nil, 0)
		if parseErr != nil {
			return PackageAPI{}, fmt.Errorf("parse %s: %w", name, parseErr)
		}
		if api.PackageName == "" {
			api.PackageName = parsed.Name.Name
		}
		for _, decl := range parsed.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.TYPE {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || !ts.Name.IsExported() {
						continue
					}
					api.Types = append(api.Types, formatNode(fset, ts))
				}
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				sig := FuncSignature{
					Name:      d.Name.Name,
					Signature: formatFuncSignature(fset, d),
				}
				if d.Recv != nil && len(d.Recv.List) > 0 {
					sig.RecvType = formatNode(fset, d.Recv.List[0].Type)
				}
				if d.Type.Params != nil {
					for _, field := range d.Type.Params.List {
						if len(field.Names) == 0 {
							sig.ParamCount++
						} else {
							sig.ParamCount += len(field.Names)
						}
					}
				}
				if d.Type.Results != nil {
					for _, field := range d.Type.Results.List {
						if ident, ok := field.Type.(*ast.Ident); ok && ident.Name == "error" {
							sig.HasError = true
						}
					}
				}
				api.Funcs = append(api.Funcs, sig)
			}
		}
	}
	return api, nil
}

// FormatSummary renders a concise, deterministic summary of a package's
// compiled API signatures for Phase-2 test generation prompts.
func (a PackageAPI) FormatSummary() string {
	if a.PackageName == "" || (len(a.Types) == 0 && len(a.Funcs) == 0) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n", a.PackageName)
	for _, t := range a.Types {
		fmt.Fprintf(&b, "type %s\n", t)
	}
	for _, fn := range a.Funcs {
		fmt.Fprintf(&b, "%s\n", fn.Signature)
	}
	return strings.TrimSpace(b.String())
}

// GenerateTestSkeleton deterministically generates a compiling Go *_test.go
// skeleton from a package's extracted AST API (similar to gotests, using only
// the Go standard library).
func GenerateTestSkeleton(api PackageAPI) (string, error) {
	if api.PackageName == "" {
		return "", fmt.Errorf("cannot generate test skeleton for empty package")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\nimport \"testing\"\n", api.PackageName)
	seen := make(map[string]bool)
	for _, fn := range api.Funcs {
		testName := "Test" + fn.Name
		if fn.RecvType != "" {
			cleanRecv := strings.TrimLeft(fn.RecvType, "*")
			testName = "Test" + cleanRecv + "_" + fn.Name
		}
		if seen[testName] {
			continue
		}
		seen[testName] = true
		fmt.Fprintf(&b, "\n// %s\nfunc %s(t *testing.T) {\n\tt.Run(\"basic\", func(t *testing.T) {\n\t\tt.Helper()\n\t})\n}\n",
			fn.Signature, testName)
	}
	formatted, err := format.Source([]byte(b.String()))
	if err != nil {
		return "", err
	}
	return string(formatted), nil
}

// CompileCheckWorkspace stages scaffoldRoot and optional workspaceRoot into a
// temporary hermetic Go module and runs `go build ./...` (or `go test -c` for
// pkgRelDir when compileTests is true).
func CompileCheckWorkspace(ctx context.Context, scaffoldRoot, workspaceRoot, pkgRelDir string, compileTests bool) error {
	tmpDir, err := os.MkdirTemp("", "gossoon-compilecheck-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	goMod := fmt.Sprintf("module %s/workspace\n\ngo 1.24\n", repoModulePath)
	if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goMod), 0o600); err != nil {
		return err
	}
	if scaffoldRoot != "" {
		if err := copyGoFiles(scaffoldRoot, tmpDir); err != nil {
			return err
		}
	}
	if workspaceRoot != "" {
		if err := copyGoFiles(workspaceRoot, tmpDir); err != nil {
			return err
		}
	}

	var args []string
	if compileTests {
		target := "."
		if trimmed := strings.Trim(filepath.ToSlash(filepath.Clean(pkgRelDir)), "/"); trimmed != "" && trimmed != "." {
			target = "./" + trimmed
		}
		args = []string{"test", "-c", "-o", os.DevNull, target}
	} else {
		args = []string{"test", "-run=^$", "./..."}
	}
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = tmpDir
	cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed == "" {
			return err
		}
		return fmt.Errorf("%s", trimmed)
	}
	return nil
}

func copyGoFiles(srcRoot, dstRoot string) error {
	if _, err := os.Stat(srcRoot); os.IsNotExist(err) {
		return nil
	}
	return filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return err
		}
		rel, err := filepath.Rel(srcRoot, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstRoot, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	})
}

// PruneOtherStepPaths drops fs checks that name another step's directory from the
// project root, such as cmd/tetris in a tetris/core step. The test runs inside
// its own directory, and the worker cannot write to the other one.
func PruneOtherStepPaths(spec *StepTestSpec, draft Draft, editablePath string) {
	project := path.Dir(editablePath)
	if spec == nil || project == "." || project == "workspace" {
		return
	}
	pkgDir := strings.TrimPrefix(editablePath, "workspace/")
	contains := func(dir, p string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }
	foreign := func(raw string) bool {
		rel := normalizeSpecPath(raw, pkgDir)
		for _, target := range []string{path.Join(editablePath, rel), path.Join(project, rel)} {
			for _, step := range draft.Steps {
				other := step.EditablePath
				if !contains(other, editablePath) && !contains(editablePath, other) &&
					(contains(other, target) || contains(target, other) && target != project) {
					return true
				}
			}
		}
		return false
	}
	tests := spec.Tests[:0]
	for _, tc := range spec.Tests {
		if tc.Kind == "fs" {
			tc.Dirs = slices.DeleteFunc(tc.Dirs, foreign)
			tc.Files = slices.DeleteFunc(tc.Files, func(f FileCheck) bool { return foreign(f.Path) })
			if len(tc.Dirs) == 0 && len(tc.Files) == 0 {
				continue
			}
		}
		tests = append(tests, tc)
	}
	spec.Tests = tests
}

// PruneGuessedGoChecks limits fs tests on Go files to what the scaffold already
// contains, since any other file name or source text is a guess the worker
// cannot reliably match. A test with nothing left becomes a "pkg" test.
func PruneGuessedGoChecks(spec *StepTestSpec, scaffold Scaffold, editablePath string) {
	sources := make(map[string]string, len(scaffold.Files))
	for _, file := range scaffold.Files {
		sources[file.Path] = file.Content
	}
	pkgDir := strings.TrimPrefix(strings.TrimPrefix(editablePath, "workspace"), "/")
	if pkgDir == "" {
		pkgDir = "."
	}
	for i := range spec.Tests {
		test := &spec.Tests[i]
		if test.Kind != "fs" {
			continue
		}
		var files []FileCheck
		for _, check := range test.Files {
			target := path.Join("workspace", pkgDir, normalizeSpecPath(check.Path, pkgDir))
			if strings.HasSuffix(target, ".go") {
				source, known := sources[target]
				if !known {
					continue
				}
				var kept []string
				for _, want := range check.Contains {
					if strings.Contains(source, want) {
						kept = append(kept, want)
					}
				}
				check.Contains = kept
			}
			files = append(files, check)
		}
		dropped := len(files) < len(test.Files)
		test.Files = files
		if dropped && len(test.Dirs) == 0 && len(test.Files) == 0 {
			test.Kind, test.MinGoFiles, test.MinTestFuncs = "pkg", 1, 1
		}
	}
}

func formatNode(fset *token.FileSet, node any) string {
	var buf bytes.Buffer
	_ = printer.Fprint(&buf, fset, node)
	return buf.String()
}

func formatFuncSignature(fset *token.FileSet, fn *ast.FuncDecl) string {
	copyDecl := *fn
	copyDecl.Body = nil
	copyDecl.Doc = nil
	return formatNode(fset, &copyDecl)
}
