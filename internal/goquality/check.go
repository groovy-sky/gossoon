package goquality

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// CheckReport summarizes static code-quality findings for a single Go file.
type CheckReport struct {
	Path     string   `json:"path"`
	Clean    bool     `json:"clean"`
	Issues   []string `json:"issues,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// CheckSource runs pure-Go static diagnostics on Go source without executing it.
// Issues are compile/policy blockers (syntax, third-party imports, missing or
// unused imports, unused local variables); Warnings are maintainability hints
// (formatting drift, oversized or high-complexity functions).
func CheckSource(filename, content string) CheckReport {
	report := CheckReport{Path: filename, Clean: true}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		report.Clean = false
		report.Issues = append(report.Issues, fmt.Sprintf("syntax error: %v", err))
		return report
	}

	for _, spec := range parsed.Imports {
		importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			report.Issues = append(report.Issues, fmt.Sprintf("invalid import path %s", spec.Path.Value))
			continue
		}
		if isThirdPartyImport(importPath) {
			report.Issues = append(report.Issues, fmt.Sprintf("third-party import %q is not allowed; use only Go stdlib", importPath))
		}
	}

	if analysis, err := analyzeImports(parsed); err == nil {
		if len(analysis.missing) > 0 {
			names := make([]string, 0, len(analysis.missing))
			for name := range analysis.missing {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				report.Issues = append(report.Issues, fmt.Sprintf("missing import %q for %s", analysis.missing[name], name))
			}
		}
		var unusedImports []string
		for name, importPath := range analysis.imported {
			if !analysis.used[name] {
				unusedImports = append(unusedImports, importPath)
			}
		}
		sort.Strings(unusedImports)
		for _, imp := range unusedImports {
			report.Issues = append(report.Issues, fmt.Sprintf("unused import %q", imp))
		}
	}

	for _, u := range FindUnusedVars(fset, parsed) {
		report.Issues = append(report.Issues, fmt.Sprintf("line %d: declared and not used: %q", u.Line, u.Name))
	}
	report.Issues = append(report.Issues, FindDuplicateDecls(fset, parsed)...)

	if formatted, fmtErr := format.Source([]byte(content)); fmtErr == nil && string(formatted) != content {
		report.Warnings = append(report.Warnings, "file is not gofmt-formatted (run coreutils_go_cleanup)")
	}

	if outline, outErr := OutlineFile(filename, content); outErr == nil {
		for _, fn := range outline.Functions {
			if fn.Oversized {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"line %d: function %s is oversized (%d lines, complexity=%d); split into smaller helper functions",
					fn.StartLine, fn.Name, fn.Lines, fn.Complexity))
			}
		}
	}

	report.Clean = len(report.Issues) == 0
	return report
}

type declSite struct {
	name string
	line int
}

func extractTopLevelDecls(fset *token.FileSet, parsed *ast.File) []declSite {
	var decls []declSite
	for _, d := range parsed.Decls {
		switch decl := d.(type) {
		case *ast.FuncDecl:
			name := decl.Name.Name
			if name == "" || name == "_" || (decl.Recv == nil && name == "init") {
				continue
			}
			key := name
			if decl.Recv != nil && len(decl.Recv.List) > 0 {
				if recv := receiverTypeName(decl.Recv.List[0].Type); recv != "" {
					key = recv + "." + name
				}
			}
			decls = append(decls, declSite{name: key, line: fset.Position(decl.Name.Pos()).Line})
		case *ast.GenDecl:
			if decl.Tok != token.TYPE && decl.Tok != token.CONST && decl.Tok != token.VAR {
				continue
			}
			for _, spec := range decl.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if s.Name != nil && s.Name.Name != "" && s.Name.Name != "_" {
						decls = append(decls, declSite{name: s.Name.Name, line: fset.Position(s.Name.Pos()).Line})
					}
				case *ast.ValueSpec:
					for _, ident := range s.Names {
						if ident != nil && ident.Name != "" && ident.Name != "_" {
							decls = append(decls, declSite{name: ident.Name, line: fset.Position(ident.Pos()).Line})
						}
					}
				}
			}
		}
	}
	return decls
}

func receiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	default:
		return ""
	}
}

// FindDuplicateDecls reports top-level types, functions, methods, vars, or
// consts declared more than once in the same Go file.
func FindDuplicateDecls(fset *token.FileSet, parsed *ast.File) []string {
	seen := make(map[string]int)
	var issues []string
	for _, site := range extractTopLevelDecls(fset, parsed) {
		if prevLine, dup := seen[site.name]; dup {
			issues = append(issues, fmt.Sprintf("line %d: %s redeclared in this file (previous declaration at line %d)",
				site.line, site.name, prevLine))
			continue
		}
		seen[site.name] = site.line
	}
	return issues
}

// DeclNames lists the top-level declarations in content, with methods as
// "Type.Method". Unparseable content has none.
func DeclNames(content string) []string {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "decls.go", content, 0)
	if err != nil {
		return nil
	}
	var names []string
	for _, decl := range extractTopLevelDecls(fset, parsed) {
		names = append(names, decl.name)
	}
	return names
}

// RestoreDroppedDecls appends to content the exported declarations and tests of
// original that neither content nor elsewhere (the rest of the package) declare.
// It returns the names it put back.
func RestoreDroppedDecls(original, content string, elsewhere []string) (string, []string) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "original.go", original, parser.ParseComments)
	newFile, newErr := parser.ParseFile(token.NewFileSet(), "new.go", content, 0)
	if err != nil || newErr != nil || parsed.Name.Name != newFile.Name.Name {
		return content, nil
	}
	declared := map[string]bool{}
	for _, name := range append(DeclNames(content), elsewhere...) {
		declared[name] = true
	}

	out := content
	var restored []string
	for _, decl := range parsed.Decls {
		var names []string
		var doc *ast.CommentGroup
		switch d := decl.(type) {
		case *ast.FuncDecl:
			doc = d.Doc
		case *ast.GenDecl:
			doc = d.Doc
		}
		exported := false
		for _, site := range extractTopLevelDecls(fset, &ast.File{Decls: []ast.Decl{decl}}) {
			if declared[site.name] {
				names = nil
				break
			}
			names = append(names, site.name)
			// Test functions are exported too.
			exported = exported || ast.IsExported(site.name[strings.LastIndex(site.name, ".")+1:])
		}
		if len(names) == 0 || !exported {
			continue
		}
		start := decl.Pos()
		if doc != nil {
			start = doc.Pos()
		}
		out = strings.TrimRight(out, "\n") + "\n\n" + original[fset.Position(start).Offset:fset.Position(decl.End()).Offset] + "\n"
		restored = append(restored, names...)
	}
	if len(restored) == 0 {
		return content, nil
	}
	if cleaned, ok := NormalizeImports("restored.go", out); ok {
		out = cleaned
	}
	formatted, err := format.Source([]byte(out))
	if err != nil {
		return content, nil
	}
	return string(formatted), restored
}

// DropRedeclaredMethods removes from stub the methods that content also declares
// in the same package. Types, functions and values are left alone, so they stay
// in the file the scaffold put them in.
func DropRedeclaredMethods(stubPath, stub, content string) (string, bool) {
	fset := token.NewFileSet()
	stubFile, err := parser.ParseFile(fset, stubPath, stub, parser.ParseComments)
	if err != nil {
		return stub, false
	}
	newFset := token.NewFileSet()
	newFile, err := parser.ParseFile(newFset, "new.go", content, 0)
	if err != nil || newFile.Name.Name != stubFile.Name.Name {
		return stub, false
	}
	declared := map[string]bool{}
	for _, decl := range extractTopLevelDecls(newFset, newFile) {
		declared[decl.name] = true
	}

	out := stub
	// Back to front, so earlier offsets stay valid.
	for i := len(stubFile.Decls) - 1; i >= 0; i-- {
		fn, ok := stubFile.Decls[i].(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) == 0 ||
			!declared[receiverTypeName(fn.Recv.List[0].Type)+"."+fn.Name.Name] {
			continue
		}
		start := fn.Pos()
		if fn.Doc != nil {
			start = fn.Doc.Pos()
		}
		out = out[:fset.Position(start).Offset] + out[fset.Position(fn.End()).Offset:]
	}
	if out == stub {
		return stub, false
	}
	if cleaned, ok := NormalizeImports(stubPath, out); ok {
		out = cleaned
	}
	formatted, err := format.Source([]byte(out))
	if err != nil {
		return stub, false
	}
	return string(formatted), true
}

// CheckDirPackage rejects a file whose package does not fit the other Go files
// in its directory. It would break the build, and the worker cannot delete it.
func CheckDirPackage(targetPath, pkg, dir string) error {
	packageOf := func(name, declared string) string {
		if strings.HasSuffix(name, "_test.go") {
			return strings.TrimSuffix(declared, "_test")
		}
		return declared
	}
	entries, err := os.ReadDir(dir)
	if dir == "" || err != nil {
		return nil
	}
	want := packageOf(targetPath, pkg)
	other := ""
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || name == path.Base(targetPath) {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, parser.PackageClauseOnly)
		if err != nil {
			continue
		}
		if other = packageOf(name, parsed.Name.Name); other == want {
			return nil
		}
	}
	if other == "" {
		return nil
	}
	return fmt.Errorf("%q declares package %q, but %q holds package %q; use \"package %s\" there, or write the file to %q",
		targetPath, pkg, path.Dir(targetPath), other, other, path.Join(path.Dir(targetPath), want, path.Base(targetPath)))
}

// StripDuplicateTestFuncs removes top-level Test* functions from a *_test.go
// file that are already declared in another file of the same package, keeping
// the file if at least one non-import declaration remains.
func StripDuplicateTestFuncs(targetPath, content, dir string) (string, []string) {
	if dir == "" || !strings.HasSuffix(targetPath, "_test.go") {
		return content, nil
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, targetPath, content, parser.ParseComments)
	if err != nil {
		return content, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return content, nil
	}
	targetBase := path.Base(targetPath)
	siblingDecls := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || name == targetBase {
			continue
		}
		sfset := token.NewFileSet()
		sibling, parseErr := parser.ParseFile(sfset, filepath.Join(dir, name), nil, 0)
		if parseErr != nil || sibling.Name.Name != parsed.Name.Name {
			continue
		}
		for _, site := range extractTopLevelDecls(sfset, sibling) {
			siblingDecls[site.name] = true
		}
	}
	if len(siblingDecls) == 0 {
		return content, nil
	}
	var dropIndices []int
	var dropped []string
	remainingNonImport := 0
	for i, d := range parsed.Decls {
		if gen, ok := d.(*ast.GenDecl); ok && gen.Tok == token.IMPORT {
			continue
		}
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil &&
			strings.HasPrefix(fn.Name.Name, "Test") && siblingDecls[fn.Name.Name] {
			dropIndices = append(dropIndices, i)
			dropped = append(dropped, fn.Name.Name)
			continue
		}
		remainingNonImport++
	}
	if len(dropIndices) == 0 || remainingNonImport == 0 {
		return content, nil
	}
	out := content
	for i := len(dropIndices) - 1; i >= 0; i-- {
		fn := parsed.Decls[dropIndices[i]].(*ast.FuncDecl)
		start := fn.Pos()
		if fn.Doc != nil {
			start = fn.Doc.Pos()
		}
		out = out[:fset.Position(start).Offset] + out[fset.Position(fn.End()).Offset:]
	}
	if cleaned, ok := NormalizeImports(targetPath, out); ok {
		out = cleaned
	}
	formatted, err := format.Source([]byte(out))
	if err != nil {
		return content, nil
	}
	return string(formatted), dropped
}

// CheckPackageDuplicateDecls rejects Go source that redeclares a top-level
// symbol within itself or conflicts with another .go file in the same package
// directory.
func CheckPackageDuplicateDecls(targetPath, content, dir string) error {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, targetPath, content, 0)
	if err != nil {
		return err
	}
	if dups := FindDuplicateDecls(fset, parsed); len(dups) > 0 {
		return fmt.Errorf("%s; write each declaration only once", dups[0])
	}
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	targetBase := filepath.Base(filepath.FromSlash(targetPath))
	targetPkg := parsed.Name.Name
	targetDecls := extractTopLevelDecls(fset, parsed)
	if len(targetDecls) == 0 {
		return nil
	}
	targetSet := make(map[string]int, len(targetDecls))
	for _, d := range targetDecls {
		targetSet[d.name] = d.line
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || name == targetBase {
			continue
		}
		sibFset := token.NewFileSet()
		sibParsed, sibErr := parser.ParseFile(sibFset, filepath.Join(dir, name), nil, 0)
		if sibErr != nil || sibParsed.Name.Name != targetPkg {
			continue
		}
		for _, sib := range extractTopLevelDecls(sibFset, sibParsed) {
			if line, conflict := targetSet[sib.name]; conflict {
				if strings.HasSuffix(targetBase, "_test.go") && !strings.HasSuffix(name, "_test.go") {
					return fmt.Errorf("line %d: %s is already defined in %s:%d; do NOT redeclare package types/functions inside a *_test.go file (they are already in scope in the same package) — write only Test* functions in %s",
						line, sib.name, name, sib.line, targetBase)
				}
				return fmt.Errorf("line %d: %s redeclares symbol already defined in %s:%d; either put new code in a separate declaration or update %s with coreutils_write_file",
					line, sib.name, name, sib.line, name)
			}
		}
	}
	return nil
}
