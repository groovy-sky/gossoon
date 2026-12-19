// Package goquality provides pure-Go static analysis, AST outlining, and
// automated code hygiene (gofmt, import normalization, unused local variable
// cleanup) without executing untrusted code or external processes.
package goquality

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// MaxFuncLines is the recommended line threshold above which a function
	// should be split into smaller helper functions.
	MaxFuncLines = 50
	// MaxFuncComplexity is the recommended cyclomatic complexity threshold
	// above which a function should be decomposed.
	MaxFuncComplexity = 10
)

type FuncInfo struct {
	Name       string `json:"name"`
	Receiver   string `json:"receiver,omitempty"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	Lines      int    `json:"lines"`
	Complexity int    `json:"complexity"`
	IsTest     bool   `json:"is_test"`
	Oversized  bool   `json:"oversized,omitempty"`
}

type TypeInfo struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

type FileOutline struct {
	Path      string     `json:"path"`
	Package   string     `json:"package"`
	Imports   []string   `json:"imports,omitempty"`
	Types     []TypeInfo `json:"types,omitempty"`
	Functions []FuncInfo `json:"functions,omitempty"`
}

// OutlineFile parses a single Go file and extracts types, functions, line
// counts, and cyclomatic complexity.
func OutlineFile(path, content string) (FileOutline, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, path, content, parser.ParseComments)
	if err != nil {
		return FileOutline{}, fmt.Errorf("parse %s: %w", path, err)
	}
	outline := FileOutline{
		Path:    filepath.ToSlash(path),
		Package: parsed.Name.Name,
	}
	for _, imp := range parsed.Imports {
		outline.Imports = append(outline.Imports, strings.Trim(imp.Path.Value, `"`))
	}
	sort.Strings(outline.Imports)

	for _, decl := range parsed.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				outline.Types = append(outline.Types, TypeInfo{
					Name:      ts.Name.Name,
					Kind:      typeKind(ts.Type),
					StartLine: fset.Position(ts.Pos()).Line,
					EndLine:   fset.Position(ts.End()).Line,
				})
			}
		case *ast.FuncDecl:
			start := fset.Position(d.Pos()).Line
			end := fset.Position(d.End()).Line
			lines := end - start + 1
			if lines < 1 {
				lines = 1
			}
			complexity := calcComplexity(d.Body)
			isTest := strings.HasSuffix(path, "_test.go") && d.Recv == nil && strings.HasPrefix(d.Name.Name, "Test")
			oversized := !isTest && (lines > MaxFuncLines || complexity > MaxFuncComplexity)
			outline.Functions = append(outline.Functions, FuncInfo{
				Name:       d.Name.Name,
				Receiver:   receiverName(d.Recv),
				StartLine:  start,
				EndLine:    end,
				Lines:      lines,
				Complexity: complexity,
				IsTest:     isTest,
				Oversized:  oversized,
			})
		}
	}
	return outline, nil
}

// OutlineDir recursively outlines all .go files under root (bounded to maxFiles).
func OutlineDir(root string, maxFiles int) ([]FileOutline, bool, error) {
	if maxFiles <= 0 {
		maxFiles = 50
	}
	var paths []string
	truncated := false
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	sort.Strings(paths)
	if len(paths) > maxFiles {
		paths = paths[:maxFiles]
		truncated = true
	}
	outlines := make([]FileOutline, 0, len(paths))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, truncated, err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = filepath.Base(p)
		}
		outline, err := OutlineFile(filepath.ToSlash(rel), string(data))
		if err != nil {
			return nil, truncated, err
		}
		outlines = append(outlines, outline)
	}
	return outlines, truncated, nil
}

// FormatOutline formats file outlines into a compact, human- and model-readable
// summary highlighting oversized functions and per-function test coverage.
func FormatOutline(files []FileOutline) string {
	var b strings.Builder
	testNames := map[string]bool{}
	var nonTestFuncs []string
	for _, f := range files {
		for _, fn := range f.Functions {
			if fn.IsTest {
				testNames[strings.ToLower(fn.Name)] = true
			} else if fn.Name != "main" && fn.Name != "init" {
				nonTestFuncs = append(nonTestFuncs, fn.Name)
			}
		}
	}

	for _, f := range files {
		fmt.Fprintf(&b, "%s (package %s)\n", f.Path, f.Package)
		for _, tp := range f.Types {
			fmt.Fprintf(&b, "  type %s %s [L%d-L%d]\n", tp.Name, tp.Kind, tp.StartLine, tp.EndLine)
		}
		for _, fn := range f.Functions {
			name := fn.Name
			if fn.Receiver != "" {
				name = fmt.Sprintf("(%s).%s", fn.Receiver, fn.Name)
			}
			flag := ""
			if fn.Oversized {
				flag = fmt.Sprintf(" [SPLIT: >%d lines or complexity >%d]", MaxFuncLines, MaxFuncComplexity)
			}
			fmt.Fprintf(&b, "  func %s [L%d-L%d, %d lines, complexity=%d]%s\n",
				name, fn.StartLine, fn.EndLine, fn.Lines, fn.Complexity, flag)
		}
	}

	if len(nonTestFuncs) > 0 && len(testNames) > 0 {
		var untested []string
		seen := map[string]bool{}
		for _, name := range nonTestFuncs {
			if seen[name] {
				continue
			}
			seen[name] = true
			lower := strings.ToLower(name)
			matched := false
			for tn := range testNames {
				if strings.Contains(tn, lower) {
					matched = true
					break
				}
			}
			if !matched {
				untested = append(untested, name)
			}
		}
		if len(untested) > 0 {
			sort.Strings(untested)
			fmt.Fprintf(&b, "\nFunctions without a matching Test* name: %s\n", strings.Join(untested, ", "))
		}
	}
	return b.String()
}

func typeKind(expr ast.Expr) string {
	switch expr.(type) {
	case *ast.StructType:
		return "struct"
	case *ast.InterfaceType:
		return "interface"
	default:
		return "alias"
	}
}

func receiverName(fl *ast.FieldList) string {
	if fl == nil || len(fl.List) == 0 {
		return ""
	}
	return exprTypeName(fl.List[0].Type)
}

func exprTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return "*" + exprTypeName(e.X)
	case *ast.IndexExpr:
		return exprTypeName(e.X)
	case *ast.IndexListExpr:
		return exprTypeName(e.X)
	default:
		return ""
	}
}

func calcComplexity(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	complexity := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			complexity++
		case *ast.CaseClause:
			if len(node.List) > 0 {
				complexity++
			}
		case *ast.CommClause:
			if node.Comm != nil {
				complexity++
			}
		case *ast.BinaryExpr:
			if node.Op == token.LAND || node.Op == token.LOR {
				complexity++
			}
		}
		return true
	})
	return complexity
}
