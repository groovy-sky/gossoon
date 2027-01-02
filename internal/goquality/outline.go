// Package goquality provides pure-Go static analysis, AST outlining, and
// automated code hygiene (gofmt, import normalization, unused local variable
// cleanup) without executing untrusted code or external processes.
package goquality

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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

// LocalImports parses only the package and import header of a Go file (so it
// still works when function bodies have syntax errors) and returns sorted
// relative local package paths under importPrefix (for example "tictactoe/core").
func LocalImports(filename, content, importPrefix string) []string {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ImportsOnly)
	if err != nil {
		return nil
	}
	prefix := strings.TrimSuffix(importPrefix, "/") + "/"
	seen := map[string]bool{}
	var deps []string
	for _, imp := range parsed.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || !strings.HasPrefix(importPath, prefix) {
			continue
		}
		rel := strings.TrimPrefix(importPath, prefix)
		if rel != "" && !seen[rel] {
			seen[rel] = true
			deps = append(deps, rel)
		}
	}
	sort.Strings(deps)
	return deps
}

// ExportedAPI returns a compact Go declaration view of filename containing only
// its package clause and exported types, struct fields, constants, variables,
// and function/method signatures (without function bodies). Returns "" when the
// file has no exported declarations.
func ExportedAPI(filename, content string) (string, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, 0)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", filename, err)
	}
	var decls []ast.Decl
	for _, d := range parsed.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			if !ast.IsExported(decl.Name.Name) {
				continue
			}
			if decl.Recv != nil && len(decl.Recv.List) > 0 {
				if recv := receiverTypeName(decl.Recv.List[0].Type); recv != "" && !ast.IsExported(recv) {
					continue
				}
			}
			sig := *decl
			sig.Doc = nil
			sig.Body = nil
			decls = append(decls, &sig)
		case *ast.GenDecl:
			if decl.Tok != token.TYPE && decl.Tok != token.CONST && decl.Tok != token.VAR {
				continue
			}
			// Preserve const blocks with implicit values (iota enums) intact when
			// at least one constant is exported, so dropping `_ Type = iota` does
			// not break subsequent constants.
			if decl.Tok == token.CONST {
				hasExported, hasImplicit := false, false
				for _, s := range decl.Specs {
					if vs, ok := s.(*ast.ValueSpec); ok {
						if len(vs.Values) == 0 {
							hasImplicit = true
						}
						for _, n := range vs.Names {
							if ast.IsExported(n.Name) {
								hasExported = true
							}
						}
					}
				}
				if hasExported && hasImplicit {
					gd := *decl
					gd.Doc = nil
					decls = append(decls, &gd)
					continue
				}
			}
			var specs []ast.Spec
			for _, s := range decl.Specs {
				switch spec := s.(type) {
				case *ast.TypeSpec:
					if !ast.IsExported(spec.Name.Name) {
						continue
					}
					cp := *spec
					cp.Doc = nil
					cp.Comment = nil
					if st, ok := spec.Type.(*ast.StructType); ok && st.Fields != nil {
						var fields []*ast.Field
						for _, f := range st.Fields.List {
							if len(f.Names) == 0 {
								if ast.IsExported(receiverTypeName(f.Type)) {
									fields = append(fields, f)
								}
								continue
							}
							var exportedNames []*ast.Ident
							for _, n := range f.Names {
								if ast.IsExported(n.Name) {
									exportedNames = append(exportedNames, n)
								}
							}
							if len(exportedNames) > 0 {
								fc := *f
								fc.Names = exportedNames
								fc.Doc = nil
								fc.Comment = nil
								fields = append(fields, &fc)
							}
						}
						stCopy := *st
						stCopy.Fields = &ast.FieldList{List: fields}
						cp.Type = &stCopy
					}
					specs = append(specs, &cp)
				case *ast.ValueSpec:
					hasExported := false
					for _, n := range spec.Names {
						if ast.IsExported(n.Name) {
							hasExported = true
							break
						}
					}
					if !hasExported {
						continue
					}
					cp := *spec
					cp.Doc = nil
					cp.Comment = nil
					specs = append(specs, &cp)
				}
			}
			if len(specs) > 0 {
				gd := *decl
				gd.Doc = nil
				gd.Specs = specs
				decls = append(decls, &gd)
			}
		}
	}
	if len(decls) == 0 {
		return "", nil
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "package %s\n", parsed.Name.Name)
	for _, d := range decls {
		b.WriteByte('\n')
		if err := format.Node(&b, fset, d); err != nil {
			return "", err
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String()), nil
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
