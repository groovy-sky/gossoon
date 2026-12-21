package goquality

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

const repoModulePath = "github.com/groovy-sky/gossoon"

// UnusedVar describes a local variable that is declared and never read.
type UnusedVar struct {
	Name string `json:"name"`
	Line int    `json:"line"`
	pos  token.Pos
	ident *ast.Ident
}

// CleanupResult reports the outcome of automated Go source hygiene.
type CleanupResult struct {
	Content         string   `json:"-"`
	Changed         bool     `json:"changed"`
	Formatted       bool     `json:"formatted"`
	ImportsFixed    bool     `json:"imports_fixed"`
	RemovedVars     []string `json:"removed_vars,omitempty"`
	RemainingIssues []string `json:"remaining_issues,omitempty"`
}

// FindUnusedVars detects local variables that are declared inside function
// bodies and never read in their lexical scope.
func FindUnusedVars(fset *token.FileSet, parsed *ast.File) []UnusedVar {
	checker := &unusedVarChecker{fset: fset}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		checker.push()
		if fn.Type != nil {
			checker.declareFieldList(fn.Type.Params)
			checker.declareFieldList(fn.Type.Results)
		}
		checker.walkStmtList(fn.Body.List)
		checker.pop()
	}
	sort.Slice(checker.unused, func(i, j int) bool {
		return checker.unused[i].pos < checker.unused[j].pos
	})
	return checker.unused
}

// CleanupSource formats Go source with gofmt, normalizes stdlib/local imports,
// and cleans up unused local variables in function bodies.
func CleanupSource(filename, content string) (CleanupResult, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		return CleanupResult{}, fmt.Errorf("invalid Go source: %w", err)
	}

	var result CleanupResult
	// Pass 0: fix common 1-LHS error assignments to 2-return (T, error) stdlib
	// functions (for example `err := os.Stat(...)` -> `_, err := os.Stat(...)`).
	if fixSingleErrorStdlibAssigns(parsed) {
		result.Changed = true
	}
	// Pass 1: clean up unused local variables (iterate up to 4 times so
	// removing one unused var that was the only reader of another var cascades).
	for pass := 0; pass < 4; pass++ {
		unused := FindUnusedVars(fset, parsed)
		if len(unused) == 0 {
			break
		}
		unusedIdents := make(map[*ast.Ident]string, len(unused))
		for _, u := range unused {
			unusedIdents[u.ident] = u.Name
		}
		removed := cleanUnusedVarsInFile(parsed, unusedIdents)
		if len(removed) == 0 {
			break
		}
		result.RemovedVars = append(result.RemovedVars, removed...)
		result.Changed = true
	}

	// Pass 2: render AST back to Go source, then normalize imports and gofmt.
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, parsed); err != nil {
		return CleanupResult{}, fmt.Errorf("format AST: %w", err)
	}
	current := buf.String()

	if normalized, ok := NormalizeImports(filename, current); ok {
		current = normalized
		result.ImportsFixed = true
		result.Changed = true
	}

	formatted, err := format.Source([]byte(current))
	if err != nil {
		return CleanupResult{}, fmt.Errorf("gofmt: %w", err)
	}
	if string(formatted) != content {
		result.Changed = true
	}
	if string(formatted) != current || string(formatted) != content {
		result.Formatted = true
	}
	result.Content = string(formatted)

	// Re-check for any remaining diagnostics.
	report := CheckSource(filename, result.Content)
	result.RemainingIssues = report.Issues
	return result, nil
}

var stdlibTwoValueErrorFuncs = map[string]bool{
	"os.Stat":            true,
	"os.Lstat":           true,
	"os.ReadFile":        true,
	"os.ReadDir":         true,
	"os.Open":            true,
	"os.Create":          true,
	"os.OpenFile":        true,
	"os.Getwd":           true,
	"os.UserHomeDir":     true,
	"os.MkdirTemp":       true,
	"os.CreateTemp":      true,
	"filepath.Abs":       true,
	"filepath.Rel":       true,
	"filepath.Match":     true,
	"filepath.Glob":      true,
	"strconv.Atoi":       true,
	"strconv.ParseInt":   true,
	"strconv.ParseUint":  true,
	"strconv.ParseFloat": true,
	"strconv.ParseBool":  true,
	"json.Marshal":       true,
	"json.MarshalIndent": true,
	"regexp.Compile":     true,
	"io.ReadAll":         true,
	"exec.LookPath":      true,
	"time.Parse":         true,
	"time.ParseDuration": true,
}

func fixSingleErrorStdlibAssigns(file *ast.File) bool {
	fixed := false
	ast.Inspect(file, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || (assign.Tok != token.DEFINE && assign.Tok != token.ASSIGN) {
			return true
		}
		if len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		lhsIdent, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || (lhsIdent.Name != "err" && lhsIdent.Name != "_") {
			return true
		}
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		if stdlibTwoValueErrorFuncs[pkg.Name+"."+sel.Sel.Name] {
			assign.Lhs = []ast.Expr{ast.NewIdent("_"), assign.Lhs[0]}
			fixed = true
		}
		return true
	})
	return fixed
}

func cleanUnusedVarsInFile(file *ast.File, unused map[*ast.Ident]string) []string {
	var removed []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fn.Body.List = cleanUnusedInStmtList(fn.Body.List, unused, &removed)
	}
	return removed
}

func cleanUnusedInStmtList(stmts []ast.Stmt, unused map[*ast.Ident]string, removed *[]string) []ast.Stmt {
	out := make([]ast.Stmt, 0, len(stmts))
	for _, stmt := range stmts {
		cleaned := cleanUnusedInStmt(stmt, unused, removed)
		if cleaned != nil {
			out = append(out, cleaned)
		}
	}
	return out
}

func cleanUnusedInStmt(stmt ast.Stmt, unused map[*ast.Ident]string, removed *[]string) ast.Stmt {
	switch s := stmt.(type) {
	case nil:
		return nil
	case *ast.BlockStmt:
		s.List = cleanUnusedInStmtList(s.List, unused, removed)
		return s
	case *ast.IfStmt:
		s.Init = cleanUnusedInStmt(s.Init, unused, removed)
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		s.Else = cleanUnusedInStmt(s.Else, unused, removed)
		return s
	case *ast.ForStmt:
		s.Init = cleanUnusedInStmt(s.Init, unused, removed)
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		return s
	case *ast.RangeStmt:
		if s.Tok == token.DEFINE {
			if ident, ok := s.Key.(*ast.Ident); ok {
				if name, isUnused := unused[ident]; isUnused {
					ident.Name = "_"
					*removed = append(*removed, name)
				}
			}
			if ident, ok := s.Value.(*ast.Ident); ok {
				if name, isUnused := unused[ident]; isUnused {
					ident.Name = "_"
					*removed = append(*removed, name)
				}
			}
			keyBlank := s.Key == nil || isBlankIdent(s.Key)
			valBlank := s.Value == nil || isBlankIdent(s.Value)
			if keyBlank && valBlank {
				s.Key = nil
				s.Value = nil
				s.Tok = token.ILLEGAL
			}
		}
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		return s
	case *ast.SwitchStmt:
		s.Init = cleanUnusedInStmt(s.Init, unused, removed)
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		return s
	case *ast.TypeSwitchStmt:
		s.Init = cleanUnusedInStmt(s.Init, unused, removed)
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		return s
	case *ast.SelectStmt:
		if s.Body != nil {
			s.Body.List = cleanUnusedInStmtList(s.Body.List, unused, removed)
		}
		return s
	case *ast.CaseClause:
		s.Body = cleanUnusedInStmtList(s.Body, unused, removed)
		return s
	case *ast.CommClause:
		s.Comm = cleanUnusedInStmt(s.Comm, unused, removed)
		s.Body = cleanUnusedInStmtList(s.Body, unused, removed)
		return s
	case *ast.AssignStmt:
		if s.Tok != token.DEFINE {
			return s
		}
		anyRemoved := false
		for _, lhs := range s.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok {
				continue
			}
			if name, isUnused := unused[ident]; isUnused {
				ident.Name = "_"
				*removed = append(*removed, name)
				anyRemoved = true
			}
		}
		if !anyRemoved {
			return s
		}
		allBlank := true
		for _, lhs := range s.Lhs {
			if !isBlankIdent(lhs) {
				allBlank = false
				break
			}
		}
		if allBlank {
			if allPureExprs(s.Rhs) {
				return nil
			}
			s.Tok = token.ASSIGN
		}
		return s
	case *ast.DeclStmt:
		gen, ok := s.Decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			return s
		}
		keptSpecs := make([]ast.Spec, 0, len(gen.Specs))
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				keptSpecs = append(keptSpecs, spec)
				continue
			}
			allSpecUnused := len(vs.Names) > 0
			for _, name := range vs.Names {
				if _, isUnused := unused[name]; !isUnused {
					allSpecUnused = false
					break
				}
			}
			if allSpecUnused && allPureExprs(vs.Values) {
				for _, name := range vs.Names {
					*removed = append(*removed, name.Name)
				}
				continue
			}
			for _, name := range vs.Names {
				if orig, isUnused := unused[name]; isUnused {
					name.Name = "_"
					*removed = append(*removed, orig)
				}
			}
			keptSpecs = append(keptSpecs, vs)
		}
		if len(keptSpecs) == 0 {
			return nil
		}
		gen.Specs = keptSpecs
		return s
	default:
		return s
	}
}

func isBlankIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "_"
}

// allPureExprs returns true when none of the expressions contain function calls,
// channel receives, or other side-effecting operations.
func allPureExprs(exprs []ast.Expr) bool {
	for _, expr := range exprs {
		pure := true
		ast.Inspect(expr, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CallExpr:
				pure = false
				return false
			case *ast.UnaryExpr:
				if node.Op == token.ARROW {
					pure = false
					return false
				}
			}
			return true
		})
		if !pure {
			return false
		}
	}
	return true
}

// NormalizeImports removes unused stdlib/module-local imports and adds missing
// common stdlib imports in syntactically valid Go source.
func NormalizeImports(filename, content string) (string, bool) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		return content, false
	}
	analysis, err := analyzeImports(parsed)
	if err != nil {
		return content, false
	}

	hasUnused := false
	for name, importPath := range analysis.imported {
		if !analysis.used[name] && !isThirdPartyImport(importPath) {
			hasUnused = true
			break
		}
	}
	if !hasUnused && len(analysis.missing) == 0 {
		return content, false
	}

	cmap := ast.NewCommentMap(fset, parsed, parsed.Comments)
	var firstImportDecl *ast.GenDecl
	keptDecls := make([]ast.Decl, 0, len(parsed.Decls))
	for _, decl := range parsed.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.IMPORT {
			keptDecls = append(keptDecls, decl)
			continue
		}
		keptSpecs := make([]ast.Spec, 0, len(gen.Specs))
		for _, spec := range gen.Specs {
			imp, ok := spec.(*ast.ImportSpec)
			if !ok {
				keptSpecs = append(keptSpecs, spec)
				continue
			}
			importPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				keptSpecs = append(keptSpecs, spec)
				continue
			}
			localName := importSpecLocalName(imp, importPath)
			if localName == "_" || localName == "." || localName == "" ||
				isThirdPartyImport(importPath) || analysis.used[localName] {
				keptSpecs = append(keptSpecs, spec)
			}
		}
		if len(keptSpecs) == 0 {
			continue
		}
		gen.Specs = keptSpecs
		if firstImportDecl == nil {
			firstImportDecl = gen
		}
		keptDecls = append(keptDecls, gen)
	}
	parsed.Decls = keptDecls

	if len(analysis.missing) > 0 {
		missingPaths := make([]string, 0, len(analysis.missing))
		for _, stdPath := range analysis.missing {
			missingPaths = append(missingPaths, stdPath)
		}
		sort.Strings(missingPaths)
		newSpecs := make([]ast.Spec, 0, len(missingPaths))
		for _, stdPath := range missingPaths {
			newSpecs = append(newSpecs, &ast.ImportSpec{
				Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(stdPath)},
			})
		}
		if firstImportDecl != nil {
			firstImportDecl.Specs = append(firstImportDecl.Specs, newSpecs...)
		} else {
			importDecl := &ast.GenDecl{
				Tok:   token.IMPORT,
				Specs: newSpecs,
			}
			parsed.Decls = append([]ast.Decl{importDecl}, parsed.Decls...)
		}
	}

	parsed.Comments = cmap.Filter(parsed).Comments()
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, parsed); err != nil {
		return content, false
	}
	return buf.String(), true
}

var commonStdlibPackages = map[string]string{
	"bufio":    "bufio",
	"bytes":    "bytes",
	"context":  "context",
	"errors":   "errors",
	"exec":     "os/exec",
	"filepath": "path/filepath",
	"flag":     "flag",
	"fmt":      "fmt",
	"hex":      "encoding/hex",
	"http":     "net/http",
	"httptest": "net/http/httptest",
	"io":       "io",
	"json":     "encoding/json",
	"maps":     "maps",
	"math":     "math",
	"os":       "os",
	"rand":     "math/rand",
	"reflect":  "reflect",
	"regexp":   "regexp",
	"sha256":   "crypto/sha256",
	"slices":   "slices",
	"sort":     "sort",
	"strconv":  "strconv",
	"strings":  "strings",
	"sync":     "sync",
	"testing":  "testing",
	"time":     "time",
	"unicode":  "unicode",
	"utf8":     "unicode/utf8",
}

type importAnalysis struct {
	imported map[string]string
	used     map[string]bool
	missing  map[string]string
}

func analyzeImports(file *ast.File) (importAnalysis, error) {
	imported := make(map[string]string, len(file.Imports))
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return importAnalysis{}, fmt.Errorf("invalid import path %s: %w", spec.Path.Value, err)
		}
		localName := importSpecLocalName(spec, importPath)
		if localName == "_" || localName == "." || localName == "" {
			continue
		}
		imported[localName] = importPath
	}

	used := make(map[string]bool, len(imported))
	missing := make(map[string]string)
	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || !sel.Sel.IsExported() {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok || ident.Obj != nil {
			return true
		}
		if _, ok := imported[ident.Name]; ok {
			used[ident.Name] = true
			return true
		}
		if stdPath, ok := commonStdlibPackages[ident.Name]; ok && ident.Name != file.Name.Name {
			missing[ident.Name] = stdPath
		}
		return true
	})

	return importAnalysis{imported: imported, used: used, missing: missing}, nil
}

func importSpecLocalName(spec *ast.ImportSpec, importPath string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	base := path.Base(importPath)
	if len(base) >= 2 && base[0] == 'v' && base[1] >= '2' && base[1] <= '9' {
		allDigits := true
		for _, r := range base[1:] {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			parent := path.Base(path.Dir(importPath))
			if parent != "." && parent != "/" {
				return parent
			}
		}
	}
	return base
}

func isThirdPartyImport(importPath string) bool {
	if importPath == repoModulePath || strings.HasPrefix(importPath, repoModulePath+"/") {
		return false
	}
	first, _, _ := strings.Cut(importPath, "/")
	return strings.Contains(first, ".")
}

type localVar struct {
	name  string
	pos   token.Pos
	ident *ast.Ident
	used  bool
}

type varScope struct {
	vars map[string]*localVar
}

type unusedVarChecker struct {
	fset   *token.FileSet
	scopes []*varScope
	unused []UnusedVar
}

func (c *unusedVarChecker) push() {
	c.scopes = append(c.scopes, &varScope{vars: map[string]*localVar{}})
}

func (c *unusedVarChecker) pop() {
	top := c.scopes[len(c.scopes)-1]
	c.scopes = c.scopes[:len(c.scopes)-1]
	for _, v := range top.vars {
		if !v.used {
			c.unused = append(c.unused, UnusedVar{
				Name:  v.name,
				Line:  c.fset.Position(v.pos).Line,
				pos:   v.pos,
				ident: v.ident,
			})
		}
	}
}

func (c *unusedVarChecker) declare(ident *ast.Ident, used bool) {
	if ident == nil || ident.Name == "" || ident.Name == "_" {
		return
	}
	top := c.scopes[len(c.scopes)-1]
	if _, exists := top.vars[ident.Name]; exists {
		return
	}
	top.vars[ident.Name] = &localVar{name: ident.Name, pos: ident.Pos(), ident: ident, used: used}
}

func (c *unusedVarChecker) markUsed(name string) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if v, ok := c.scopes[i].vars[name]; ok {
			v.used = true
			return
		}
	}
}

func (c *unusedVarChecker) declareFieldList(fl *ast.FieldList) {
	if fl == nil {
		return
	}
	for _, field := range fl.List {
		for _, name := range field.Names {
			c.declare(name, true)
		}
	}
}

func (c *unusedVarChecker) walkStmtList(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		c.walkStmt(stmt)
	}
}

func (c *unusedVarChecker) walkStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case nil, *ast.EmptyStmt, *ast.BranchStmt, *ast.BadStmt:
		return
	case *ast.LabeledStmt:
		c.walkStmt(s.Stmt)
	case *ast.BlockStmt:
		c.push()
		c.walkStmtList(s.List)
		c.pop()
	case *ast.ExprStmt:
		c.walkExpr(s.X)
	case *ast.SendStmt:
		c.walkExpr(s.Chan)
		c.walkExpr(s.Value)
	case *ast.IncDecStmt:
		c.walkExpr(s.X)
	case *ast.GoStmt:
		c.walkExpr(s.Call)
	case *ast.DeferStmt:
		c.walkExpr(s.Call)
	case *ast.ReturnStmt:
		for _, res := range s.Results {
			c.walkExpr(res)
		}
	case *ast.DeclStmt:
		gen, ok := s.Decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			return
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, val := range vs.Values {
				c.walkExpr(val)
			}
			for _, name := range vs.Names {
				c.declare(name, false)
			}
		}
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			c.walkExpr(rhs)
		}
		switch s.Tok {
		case token.DEFINE:
			for _, lhs := range s.Lhs {
				if ident, ok := lhs.(*ast.Ident); ok {
					c.declare(ident, false)
				}
			}
		case token.ASSIGN:
			for _, lhs := range s.Lhs {
				if _, isPlainIdent := lhs.(*ast.Ident); !isPlainIdent {
					c.walkExpr(lhs)
				}
			}
		default:
			for _, lhs := range s.Lhs {
				c.walkExpr(lhs)
			}
		}
	case *ast.IfStmt:
		c.push()
		c.walkStmt(s.Init)
		c.walkExpr(s.Cond)
		c.walkStmt(s.Body)
		c.walkStmt(s.Else)
		c.pop()
	case *ast.ForStmt:
		c.push()
		c.walkStmt(s.Init)
		c.walkExpr(s.Cond)
		c.walkStmt(s.Post)
		c.walkStmt(s.Body)
		c.pop()
	case *ast.RangeStmt:
		c.push()
		c.walkExpr(s.X)
		switch s.Tok {
		case token.DEFINE:
			if ident, ok := s.Key.(*ast.Ident); ok {
				c.declare(ident, false)
			}
			if ident, ok := s.Value.(*ast.Ident); ok {
				c.declare(ident, false)
			}
		case token.ASSIGN:
			if s.Key != nil {
				if _, isPlainIdent := s.Key.(*ast.Ident); !isPlainIdent {
					c.walkExpr(s.Key)
				}
			}
			if s.Value != nil {
				if _, isPlainIdent := s.Value.(*ast.Ident); !isPlainIdent {
					c.walkExpr(s.Value)
				}
			}
		}
		c.walkStmt(s.Body)
		c.pop()
	case *ast.SwitchStmt:
		c.push()
		c.walkStmt(s.Init)
		c.walkExpr(s.Tag)
		c.walkStmt(s.Body)
		c.pop()
	case *ast.TypeSwitchStmt:
		c.push()
		c.walkStmt(s.Init)
		c.walkStmt(s.Assign)
		c.walkStmt(s.Body)
		c.pop()
	case *ast.SelectStmt:
		c.walkStmt(s.Body)
	case *ast.CaseClause:
		for _, expr := range s.List {
			c.walkExpr(expr)
		}
		c.push()
		c.walkStmtList(s.Body)
		c.pop()
	case *ast.CommClause:
		c.push()
		c.walkStmt(s.Comm)
		c.walkStmtList(s.Body)
		c.pop()
	}
}

func (c *unusedVarChecker) walkExpr(expr ast.Expr) {
	switch e := expr.(type) {
	case nil:
		return
	case *ast.Ident:
		c.markUsed(e.Name)
	case *ast.SelectorExpr:
		c.walkExpr(e.X)
	case *ast.KeyValueExpr:
		c.walkExpr(e.Key)
		c.walkExpr(e.Value)
	case *ast.FuncLit:
		c.push()
		if e.Type != nil {
			c.declareFieldList(e.Type.Params)
			c.declareFieldList(e.Type.Results)
		}
		if e.Body != nil {
			c.walkStmtList(e.Body.List)
		}
		c.pop()
	case *ast.CallExpr:
		c.walkExpr(e.Fun)
		for _, arg := range e.Args {
			c.walkExpr(arg)
		}
	case *ast.UnaryExpr:
		c.walkExpr(e.X)
	case *ast.BinaryExpr:
		c.walkExpr(e.X)
		c.walkExpr(e.Y)
	case *ast.ParenExpr:
		c.walkExpr(e.X)
	case *ast.StarExpr:
		c.walkExpr(e.X)
	case *ast.IndexExpr:
		c.walkExpr(e.X)
		c.walkExpr(e.Index)
	case *ast.IndexListExpr:
		c.walkExpr(e.X)
		for _, idx := range e.Indices {
			c.walkExpr(idx)
		}
	case *ast.SliceExpr:
		c.walkExpr(e.X)
		c.walkExpr(e.Low)
		c.walkExpr(e.High)
		c.walkExpr(e.Max)
	case *ast.TypeAssertExpr:
		c.walkExpr(e.X)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			c.walkExpr(elt)
		}
	case *ast.Ellipsis:
		c.walkExpr(e.Elt)
	}
}
