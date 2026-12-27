package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"

	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRenderBoardOutput_Step03(t *testing.T) {
	var sources []string
	err := filepath.WalkDir(".", func(file string, d fs.DirEntry, walkErr error) error {
		if walkErr == nil && !d.IsDir() {
			sources = append(sources, file)
		}
		return walkErr
	})
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	fset := token.NewFileSet()
	implFiles := 0
	realTests := 0
	for _, source := range sources {
		name := filepath.Base(source)
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasPrefix(name, "step_") && strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, parseErr := parser.ParseFile(fset, source, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		if !strings.HasSuffix(name, "_test.go") {
			if len(parsed.Decls) > 0 {
				implFiles++
			}
			continue
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Body == nil || len(fn.Body.List) == 0 {
				continue
			}
			if len(fn.Body.List) == 1 {
				if ifStmt, ok := fn.Body.List[0].(*ast.IfStmt); ok && ifStmt.Init == nil && ifStmt.Else == nil {
					if id, ok := ifStmt.Cond.(*ast.Ident); ok && id.Name == "false" {
						continue
					}
				}
			}
			hasAssert := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow", "Run":
					hasAssert = true
				}
				return true
			})
			if !hasAssert {
				continue
			}
			realTests++
		}
	}
	if implFiles < 1 {
		t.Errorf("found %d non-test .go implementation file(s), want at least 1", implFiles)
	}
	if realTests < 1 {
		t.Errorf("found %d runnable non-frozen Test* function(s) with assertions, want at least 1 (add unit tests in a separate *_test.go file such as core_test.go; do not edit step_*_test.go)", realTests)
	}
}

func TestCoreImplementation_Step03(t *testing.T) {
	var sources []string
	err := filepath.WalkDir(".", func(file string, d fs.DirEntry, walkErr error) error {
		if walkErr == nil && !d.IsDir() {
			sources = append(sources, file)
		}
		return walkErr
	})
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	fset := token.NewFileSet()
	implFiles := 0
	realTests := 0
	var testNames []string
	for _, source := range sources {
		name := filepath.Base(source)
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasPrefix(name, "step_") && strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, parseErr := parser.ParseFile(fset, source, nil, 0)
		if parseErr != nil {
			t.Fatalf("parse %s: %v", name, parseErr)
		}
		if !strings.HasSuffix(name, "_test.go") {
			if len(parsed.Decls) > 0 {
				implFiles++
			}
			continue
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") || fn.Body == nil || len(fn.Body.List) == 0 {
				continue
			}
			if len(fn.Body.List) == 1 {
				if ifStmt, ok := fn.Body.List[0].(*ast.IfStmt); ok && ifStmt.Init == nil && ifStmt.Else == nil {
					if id, ok := ifStmt.Cond.(*ast.Ident); ok && id.Name == "false" {
						continue
					}
				}
			}
			hasAssert := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow", "Run":
					hasAssert = true
					if sel.Sel.Name == "Run" && len(call.Args) > 0 {
						if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if unq, uErr := strconv.Unquote(lit.Value); uErr == nil {
								testNames = append(testNames, strings.ToLower(unq))
							}
						}
					}
				}
				return true
			})
			if !hasAssert {
				continue
			}
			realTests++
			testNames = append(testNames, strings.ToLower(fn.Name.Name))
		}
	}
	if implFiles < 1 {
		t.Errorf("found %d non-test .go implementation file(s), want at least 1", implFiles)
	}
	if realTests < 2 {
		t.Errorf("found %d runnable non-frozen Test* function(s) with assertions, want at least 2 (add unit tests in a separate *_test.go file such as core_test.go; do not edit step_*_test.go)", realTests)
	}
	norm := strings.NewReplacer(" ", "", "_", "", "-", "")
	for _, want := range []string{"render", "ansi"} {
		needle := norm.Replace(strings.ToLower(want))
		matched := false
		for _, got := range testNames {
			if strings.Contains(norm.Replace(got), needle) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("missing unit test or subtest covering %q (found tests: %v)", want, testNames)
		}
	}
}
