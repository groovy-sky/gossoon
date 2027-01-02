package contracts

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const repoModulePath = "github.com/groovy-sky/gossoon"

// WorkspaceImportPrefix is the import path of the generated code's root.
const WorkspaceImportPrefix = repoModulePath + "/workspace"

type Task struct {
	TaskID         string   `json:"task_id"`
	Requirements   []string `json:"requirements"`
	SourceRevision string   `json:"source_revision"`
	Attachments    []string `json:"attachments,omitempty"`
}

func (t Task) Validate() error {
	if t.TaskID == "" || len(t.TaskID) > 64 {
		return fmt.Errorf("task_id must contain 1-64 characters")
	}
	for _, r := range t.TaskID {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
			return fmt.Errorf("task_id contains invalid character %q", r)
		}
	}
	if t.SourceRevision == "" {
		return fmt.Errorf("source_revision is required")
	}
	if len(t.Requirements) == 0 {
		return fmt.Errorf("at least one requirement is required")
	}
	return nil
}

type Contract struct {
	SchemaVersion   int              `json:"schema_version"`
	TaskID          string           `json:"task_id"`
	Requirements    []Requirement    `json:"requirements"`
	AcceptanceTests []AcceptanceTest `json:"acceptance_tests"`
	TestFiles       []TestFile       `json:"test_files"`
	Steps           []Step           `json:"steps"`
	ScaffoldFiles   []ScaffoldFile   `json:"scaffold_files,omitempty"`
}

type Requirement struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type AcceptanceTest struct {
	ID             string   `json:"id"`
	CommandID      string   `json:"command_id"`
	RequirementIDs []string `json:"requirement_ids"`
	Step           int      `json:"step"`
}

type TestFile struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	CommandID string `json:"command_id"`
	Step      int    `json:"step"`
}

type Step struct {
	ID            int      `json:"id"`
	Summary       string   `json:"summary"`
	EditablePaths []string `json:"editable_paths"`
	PlannedFiles  []string `json:"planned_files,omitempty"`
	CheckIDs      []string `json:"check_ids"`
}

func validatePlannedFilePath(p string, editablePaths []string) error {
	clean := path.Clean(strings.TrimSpace(p))
	if clean != p || p == "." || strings.HasPrefix(p, "/") || !strings.HasPrefix(clean, "workspace/") {
		return fmt.Errorf("must be a clean workspace/ file path")
	}
	base := path.Base(clean)
	if base == "go.mod" || base == "go.sum" {
		return fmt.Errorf("must not create nested module file %q", base)
	}
	if strings.HasPrefix(base, "step_") && strings.HasSuffix(base, "_test.go") {
		return fmt.Errorf("must not reference frozen acceptance test %q", base)
	}
	if !strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, ".md") {
		return fmt.Errorf("only .go and .md planned files are supported")
	}
	within := false
	for _, editable := range editablePaths {
		trimmed := strings.TrimSuffix(editable, "/")
		if trimmed == "workspace" || strings.HasPrefix(clean, trimmed+"/") {
			within = true
			break
		}
	}
	if !within {
		return fmt.Errorf("must be inside step editable_paths (%s)", strings.Join(editablePaths, ", "))
	}
	return nil
}

func (c Contract) Validate(task Task, knownChecks map[string]struct{}) error {
	if c.SchemaVersion != 2 {
		return fmt.Errorf("unsupported schema_version %d", c.SchemaVersion)
	}
	if c.TaskID != task.TaskID {
		return fmt.Errorf("contract task_id %q does not match task %q", c.TaskID, task.TaskID)
	}
	if len(c.Requirements) != len(task.Requirements) {
		return fmt.Errorf("contract requirement count %d differs from task %d", len(c.Requirements), len(task.Requirements))
	}
	for i, requirement := range task.Requirements {
		if c.Requirements[i].Text != requirement {
			return fmt.Errorf("contract requirement %d differs from authoritative task requirement", i+1)
		}
	}
	requirements := make(map[string]struct{}, len(c.Requirements))
	for _, requirement := range c.Requirements {
		if requirement.ID == "" || requirement.Text == "" {
			return fmt.Errorf("requirement id and text are required")
		}
		if _, duplicate := requirements[requirement.ID]; duplicate {
			return fmt.Errorf("duplicate requirement %q", requirement.ID)
		}
		requirements[requirement.ID] = struct{}{}
	}
	if len(c.Steps) == 0 {
		return fmt.Errorf("contract has no steps")
	}
	steps := make(map[int]struct{}, len(c.Steps))
	for i, step := range c.Steps {
		if step.ID != i+1 {
			return fmt.Errorf("step IDs must be contiguous from 1")
		}
		if step.Summary == "" {
			return fmt.Errorf("step %d has no summary", step.ID)
		}
		steps[step.ID] = struct{}{}
		if len(step.EditablePaths) == 0 || len(step.CheckIDs) == 0 {
			return fmt.Errorf("step %d requires editable paths and checks", step.ID)
		}
		for _, p := range step.EditablePaths {
			clean := path.Clean(strings.TrimSpace(p))
			if clean != p || p == "." || strings.HasPrefix(p, "/") ||
				(clean != "workspace" && !strings.HasPrefix(clean, "workspace/")) {
				return fmt.Errorf("step %d contains non-workspace path %q", step.ID, p)
			}
		}
		for _, pf := range step.PlannedFiles {
			if err := validatePlannedFilePath(pf, step.EditablePaths); err != nil {
				return fmt.Errorf("step %d planned file %q: %w", step.ID, pf, err)
			}
		}
		for _, checkID := range step.CheckIDs {
			if _, ok := knownChecks[checkID]; !ok {
				return fmt.Errorf("step %d uses unknown check %q", step.ID, checkID)
			}
		}
	}
	if len(c.AcceptanceTests) == 0 {
		return fmt.Errorf("contract has no acceptance tests")
	}
	if len(c.TestFiles) == 0 {
		return fmt.Errorf("contract has no frozen acceptance test files")
	}
	testIDs := make(map[string]struct{}, len(c.AcceptanceTests))
	mappedRequirements := make(map[string]struct{})
	for _, test := range c.AcceptanceTests {
		if test.ID == "" {
			return fmt.Errorf("acceptance test id is required")
		}
		if _, duplicate := testIDs[test.ID]; duplicate {
			return fmt.Errorf("duplicate acceptance test %q", test.ID)
		}
		testIDs[test.ID] = struct{}{}
		if _, ok := steps[test.Step]; !ok {
			return fmt.Errorf("test %q refers to missing step %d", test.ID, test.Step)
		}
		if _, ok := knownChecks[test.CommandID]; !ok {
			return fmt.Errorf("test %q uses unknown check %q", test.ID, test.CommandID)
		}
		if len(test.RequirementIDs) == 0 {
			return fmt.Errorf("test %q maps no requirements", test.ID)
		}
		for _, requirementID := range test.RequirementIDs {
			if _, ok := requirements[requirementID]; !ok {
				return fmt.Errorf("test %q maps unknown requirement %q", test.ID, requirementID)
			}
			mappedRequirements[requirementID] = struct{}{}
		}
	}
	for requirementID := range requirements {
		if _, ok := mappedRequirements[requirementID]; !ok {
			return fmt.Errorf("requirement %q has no acceptance test", requirementID)
		}
	}
	testPaths := make(map[string]bool, len(c.TestFiles))
	for _, file := range c.TestFiles {
		clean := path.Clean(file.Path)
		if clean != file.Path || !strings.HasPrefix(clean, "workspace/") || file.Content == "" {
			return fmt.Errorf("acceptance test file %q must be bounded under workspace and non-empty", file.Path)
		}
		if testPaths[file.Path] {
			return fmt.Errorf("duplicate acceptance test file %q", file.Path)
		}
		testPaths[file.Path] = true
		if _, ok := steps[file.Step]; !ok {
			return fmt.Errorf("test file %q refers to missing step %d", file.Path, file.Step)
		}
		if _, ok := knownChecks[file.CommandID]; !ok {
			return fmt.Errorf("test file %q uses unknown check %q", file.Path, file.CommandID)
		}
		if strings.HasSuffix(clean, ".go") {
			if err := ValidateGoTest(clean, file.Content); err != nil {
				return fmt.Errorf("test file %q: %w", file.Path, err)
			}
		}
	}
	if len(c.ScaffoldFiles) > 0 {
		allowedDirs := make([]string, 0, len(c.Steps))
		for _, step := range c.Steps {
			allowedDirs = append(allowedDirs, step.EditablePaths...)
		}
		scaffoldPaths := make(map[string]bool, len(c.ScaffoldFiles))
		for _, file := range c.ScaffoldFiles {
			clean := path.Clean(file.Path)
			if clean != file.Path || !strings.HasPrefix(clean, "workspace/") ||
				!strings.HasSuffix(clean, ".go") || strings.HasSuffix(clean, "_test.go") ||
				strings.TrimSpace(file.Content) == "" {
				return fmt.Errorf("scaffold file %q must be a non-empty non-test .go file under workspace/", file.Path)
			}
			if scaffoldPaths[file.Path] {
				return fmt.Errorf("duplicate scaffold file %q", file.Path)
			}
			if testPaths[file.Path] {
				return fmt.Errorf("scaffold file %q collides with acceptance test file", file.Path)
			}
			if !isWithinAnyEditablePath(clean, allowedDirs) {
				return fmt.Errorf("scaffold file %q is outside contract editable paths", file.Path)
			}
			scaffoldPaths[file.Path] = true
		}
	}
	return nil
}

func hasRunnableGoTest(file *ast.File) bool {
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Recv == nil && strings.HasPrefix(function.Name.Name, "Test") &&
			len(function.Type.Params.List) > 0 && function.Body != nil && len(function.Body.List) > 0 {
			return true
		}
	}
	return false
}

func ValidateGoTest(filename, content string) error {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		return fmt.Errorf("invalid Go source: %w", err)
	}
	if err := validateImports(parsed); err != nil {
		return err
	}
	if strings.HasSuffix(filename, "_test.go") {
		if hasIgnoreBuildTag(parsed) {
			return fmt.Errorf("contains ignore build tag")
		}
		if !hasRunnableGoTest(parsed) {
			return fmt.Errorf("contains no runnable Go test")
		}
		if err := validateTestPackageName(filename, parsed); err != nil {
			return err
		}
		if err := validateTestFilePaths(filename, parsed); err != nil {
			return err
		}
		if err := validateUnusedLocalVars(fset, parsed); err != nil {
			return err
		}
		if err := validateStdlibCalls(fset, parsed); err != nil {
			return err
		}
	}
	return nil
}

func validateTestPackageName(filename string, parsed *ast.File) error {
	cleanName := path.Clean(strings.ReplaceAll(filename, `\`, "/"))
	pkgDir := path.Dir(cleanName)
	if path.Base(path.Dir(pkgDir)) == "cmd" {
		if parsed.Name.Name != "main" && parsed.Name.Name != "main_test" {
			return fmt.Errorf("test in command directory %q declares package %q; use \"package main\" or \"package main_test\"",
				pkgDir, parsed.Name.Name)
		}
	}
	return nil
}

// knownStdlibReturnCounts lists common multi-return Go stdlib functions so
// arity mismatches (such as `err := os.Stat(...)`) are caught even when the
// Go toolchain/importer is unavailable (for example inside controller images).
var knownStdlibReturnCounts = map[string]int{
	"os.Stat":               2,
	"os.Lstat":              2,
	"os.ReadFile":           2,
	"os.ReadDir":            2,
	"os.Open":               2,
	"os.Create":             2,
	"os.OpenFile":           2,
	"os.Getwd":              2,
	"os.UserHomeDir":        2,
	"os.MkdirTemp":          2,
	"os.CreateTemp":         2,
	"filepath.Abs":          2,
	"filepath.Rel":          2,
	"filepath.Match":        2,
	"filepath.Glob":         2,
	"strconv.Atoi":          2,
	"strconv.ParseInt":      2,
	"strconv.ParseUint":     2,
	"strconv.ParseFloat":    2,
	"strconv.ParseBool":     2,
	"strconv.Unquote":       2,
	"json.Marshal":          2,
	"json.MarshalIndent":    2,
	"regexp.Compile":        2,
	"io.ReadAll":            2,
	"exec.LookPath":         2,
	"time.Parse":            2,
	"time.ParseDuration":    2,
	"strings.Cut":           3,
	"strings.CutPrefix":     2,
	"strings.CutSuffix":     2,
}

func validateStdlibCalls(fset *token.FileSet, parsed *ast.File) error {
	var arityErr error
	ast.Inspect(parsed, func(n ast.Node) bool {
		if arityErr != nil {
			return false
		}
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Rhs) != 1 {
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
		qualified := pkg.Name + "." + sel.Sel.Name
		want, known := knownStdlibReturnCounts[qualified]
		if known && len(assign.Lhs) != want {
			line := fset.Position(assign.Pos()).Line
			arityErr = fmt.Errorf("line %d: assignment mismatch: %d variable(s) but %s returns %d values",
				line, len(assign.Lhs), qualified, want)
			return false
		}
		return true
	})
	if arityErr != nil {
		return arityErr
	}

	// Best-effort go/types check against stdlib packages. Undefined symbols from
	// not-yet-implemented package code and missing GOROOT imports are ignored.
	defaultImporter := importer.Default()
	_, stdlibErr := defaultImporter.Import("testing")
	stdlibAvailable := stdlibErr == nil
	var firstTypeErr string
	conf := types.Config{
		Importer: defaultImporter,
		Error: func(err error) {
			if firstTypeErr != "" {
				return
			}
			te, ok := err.(types.Error)
			if !ok {
				return
			}
			msg := te.Msg
			if strings.HasPrefix(msg, "could not import ") {
				if stdlibAvailable && !strings.Contains(msg, repoModulePath) {
					line := fset.Position(te.Pos).Line
					firstTypeErr = fmt.Sprintf("line %d: %s", line, msg)
				}
				return
			}
			if strings.Contains(msg, "undefined:") ||
				strings.Contains(msg, "undeclared name:") {
				return
			}
			if isDefiniteCompileError(msg) {
				line := fset.Position(te.Pos).Line
				firstTypeErr = fmt.Sprintf("line %d: %s", line, msg)
			}
		},
	}
	_, _ = conf.Check(parsed.Name.Name, fset, []*ast.File{parsed}, nil)
	if firstTypeErr != "" {
		return fmt.Errorf("%s", firstTypeErr)
	}
	return nil
}

func isDefiniteCompileError(msg string) bool {
	for _, needle := range []string{
		"assignment mismatch:",
		"not enough arguments in call to",
		"too many arguments in call to",
		"has no field or method",
		"cannot use ",
		"multiple-value ",
		"invalid operation:",
		"cannot convert ",
		"no new variables on left side of :=",
		"redeclared in this block",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

type localVar struct {
	name string
	pos  token.Pos
	used bool
}

type varScope struct {
	vars map[string]*localVar
}

type unusedVarChecker struct {
	fset       *token.FileSet
	scopes     []*varScope
	firstErr   *localVar
	firstUndef *ast.Ident
}

// validateUnusedLocalVars rejects Go test files with local variables that are
// declared and never read, or undeclared local variables assigned with "=",
// which would otherwise cause compile/vet failures after the acceptance test
// is frozen.
func validateUnusedLocalVars(fset *token.FileSet, parsed *ast.File) error {
	checker := &unusedVarChecker{fset: fset}
	checker.push()
	for _, decl := range parsed.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range vs.Names {
				checker.declare(name, true)
			}
		}
	}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		checker.push()
		checker.declareFieldList(fn.Recv)
		if fn.Type != nil {
			checker.declareFieldList(fn.Type.Params)
			checker.declareFieldList(fn.Type.Results)
		}
		checker.walkStmtList(fn.Body.List)
		checker.pop()
	}
	checker.pop()
	if checker.firstUndef != nil {
		line := fset.Position(checker.firstUndef.Pos()).Line
		return fmt.Errorf("line %d: undefined local variable %q on left-hand side of \"=\"; declare with \":=\" or use \"_\"",
			line, checker.firstUndef.Name)
	}
	if checker.firstErr != nil {
		line := fset.Position(checker.firstErr.pos).Line
		return fmt.Errorf("declared and not used: %q at line %d; use \"_\" or reference %q",
			checker.firstErr.name, line, checker.firstErr.name)
	}
	return nil
}

func (c *unusedVarChecker) isDeclared(name string) bool {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if _, ok := c.scopes[i].vars[name]; ok {
			return true
		}
	}
	return false
}

func (c *unusedVarChecker) checkAssignedIdent(ident *ast.Ident) {
	if ident == nil || ident.Name == "" || ident.Name == "_" || ast.IsExported(ident.Name) {
		return
	}
	if !c.isDeclared(ident.Name) && (c.firstUndef == nil || ident.Pos() < c.firstUndef.Pos()) {
		c.firstUndef = ident
	}
}

func (c *unusedVarChecker) push() {
	c.scopes = append(c.scopes, &varScope{vars: map[string]*localVar{}})
}

func (c *unusedVarChecker) pop() {
	top := c.scopes[len(c.scopes)-1]
	c.scopes = c.scopes[:len(c.scopes)-1]
	for _, v := range top.vars {
		if !v.used && (c.firstErr == nil || v.pos < c.firstErr.pos) {
			c.firstErr = v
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
	top.vars[ident.Name] = &localVar{name: ident.Name, pos: ident.Pos(), used: used}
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
				if ident, isPlainIdent := lhs.(*ast.Ident); isPlainIdent {
					c.checkAssignedIdent(ident)
				} else {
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
				if ident, isPlainIdent := s.Key.(*ast.Ident); isPlainIdent {
					c.checkAssignedIdent(ident)
				} else {
					c.walkExpr(s.Key)
				}
			}
			if s.Value != nil {
				if ident, isPlainIdent := s.Value.(*ast.Ident); isPlainIdent {
					c.checkAssignedIdent(ident)
				} else {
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

// relativeTestPath maps a repository- or workspace-rooted path literal to the
// exact relative path from pkgDir (where `go test` runs).
func relativeTestPath(lit, pkgDir string) string {
	cleaned := path.Clean(strings.ReplaceAll(lit, `\`, "/"))
	cleaned = strings.TrimPrefix(cleaned, "/workspace/")
	cleaned = strings.TrimPrefix(cleaned, "workspace/")
	if cleaned == "/workspace" || cleaned == "workspace" || cleaned == pkgDir {
		return "."
	}
	rel, err := filepath.Rel(filepath.FromSlash(pkgDir), filepath.FromSlash(cleaned))
	if err != nil {
		return strings.TrimPrefix(cleaned, pkgDir+"/")
	}
	return filepath.ToSlash(rel)
}

func isBadTestPath(lit, pkgDir string) bool {
	cleaned := path.Clean(strings.ReplaceAll(lit, `\`, "/"))
	if cleaned == "/workspace" || strings.HasPrefix(cleaned, "/workspace/") {
		return true
	}
	if cleaned == "workspace" || strings.HasPrefix(cleaned, "workspace/") {
		return true
	}
	if cleaned == pkgDir || strings.HasPrefix(cleaned, pkgDir+"/") {
		return true
	}
	topDir, _, hasSlash := strings.Cut(pkgDir, "/")
	if hasSlash && topDir != "" && (cleaned == topDir || strings.HasPrefix(cleaned, topDir+"/")) {
		return true
	}
	return false
}

// NormalizeGoTestPaths rewrites repository- or workspace-rooted filesystem path
// literals in Go test files (such as "./tetris", "tetris/game", or
// "workspace/tetris/README.md") into package-relative paths matching go test's
// working directory.
func NormalizeGoTestPaths(filename, content string) (string, bool) {
	cleanName := strings.TrimPrefix(path.Clean(strings.ReplaceAll(filename, `\`, "/")), "workspace/")
	pkgDir := path.Dir(cleanName)
	if pkgDir == "." || pkgDir == "" || pkgDir == "/" {
		return content, false
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		return content, false
	}
	changed := false
	visitTestFilePathLits(parsed, func(basic *ast.BasicLit) {
		val, unquoteErr := strconv.Unquote(basic.Value)
		if unquoteErr != nil || !isBadTestPath(val, pkgDir) {
			return
		}
		basic.Value = strconv.Quote(relativeTestPath(val, pkgDir))
		changed = true
	})
	if !changed {
		return content, false
	}
	var buf bytes.Buffer
	if err := format.Node(&buf, fset, parsed); err != nil {
		return content, false
	}
	return buf.String(), true
}

// validateTestFilePaths rejects filesystem path literals in Go tests that
// assume the repository root or /workspace as the working directory instead of
// the package directory where `go test` runs.
func validateTestFilePaths(filename string, parsed *ast.File) error {
	cleanName := strings.TrimPrefix(path.Clean(strings.ReplaceAll(filename, `\`, "/")), "workspace/")
	pkgDir := path.Dir(cleanName)
	if pkgDir == "." || pkgDir == "" || pkgDir == "/" {
		return nil
	}

	var firstErr error
	visitTestFilePathLits(parsed, func(basic *ast.BasicLit) {
		if firstErr != nil {
			return
		}
		val, err := strconv.Unquote(basic.Value)
		if err != nil {
			return
		}
		if isBadTestPath(val, pkgDir) {
			firstErr = fmt.Errorf("test uses path %q, but go test runs inside %q; use %q instead (paths relative to the package directory)",
				val, pkgDir, relativeTestPath(val, pkgDir))
		}
	})
	return firstErr
}

func visitTestFilePathLits(parsed *ast.File, visit func(*ast.BasicLit)) {
	checkLit := func(expr ast.Expr) {
		basic, ok := expr.(*ast.BasicLit)
		if !ok || basic.Kind != token.STRING {
			return
		}
		visit(basic)
	}

	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		stringVars := map[string][]ast.Expr{}
		sliceVars := map[string][]ast.Expr{}
		rangeVars := map[string][]ast.Expr{}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.ValueSpec:
				for i := 0; i < len(node.Names) && i < len(node.Values); i++ {
					name := node.Names[i].Name
					switch rhs := node.Values[i].(type) {
					case *ast.BasicLit:
						if rhs.Kind == token.STRING {
							stringVars[name] = append(stringVars[name], rhs)
						}
					case *ast.CompositeLit:
						sliceVars[name] = append(sliceVars[name], rhs.Elts...)
					}
				}
			case *ast.AssignStmt:
				for i := 0; i < len(node.Lhs) && i < len(node.Rhs); i++ {
					ident, ok := node.Lhs[i].(*ast.Ident)
					if !ok {
						continue
					}
					switch rhs := node.Rhs[i].(type) {
					case *ast.BasicLit:
						if rhs.Kind == token.STRING {
							stringVars[ident.Name] = append(stringVars[ident.Name], rhs)
						}
					case *ast.CompositeLit:
						sliceVars[ident.Name] = append(sliceVars[ident.Name], rhs.Elts...)
					}
				}
			case *ast.RangeStmt:
				valIdent, ok := node.Value.(*ast.Ident)
				if !ok || valIdent.Name == "_" {
					return true
				}
				switch x := node.X.(type) {
				case *ast.Ident:
					if elts, ok := sliceVars[x.Name]; ok {
						rangeVars[valIdent.Name] = append(rangeVars[valIdent.Name], elts...)
					}
				case *ast.CompositeLit:
					rangeVars[valIdent.Name] = append(rangeVars[valIdent.Name], x.Elts...)
				}
			}
			return true
		})

		checkExpr := func(expr ast.Expr) {
			checkLit(expr)
			if ident, ok := expr.(*ast.Ident); ok {
				for _, e := range stringVars[ident.Name] {
					checkLit(e)
				}
				for _, e := range rangeVars[ident.Name] {
					checkLit(e)
				}
			}
		}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch pkgIdent.Name + "." + sel.Sel.Name {
			case "os.Stat", "os.Lstat", "os.ReadFile", "os.Open", "os.ReadDir", "os.OpenFile", "os.Chdir",
				"os.Create", "os.Mkdir", "os.MkdirAll", "filepath.Walk", "filepath.WalkDir":
				checkExpr(call.Args[0])
				if joinCall, ok := call.Args[0].(*ast.CallExpr); ok {
					if joinSel, ok := joinCall.Fun.(*ast.SelectorExpr); ok {
						if joinPkg, ok := joinSel.X.(*ast.Ident); ok && joinPkg.Name == "filepath" && joinSel.Sel.Name == "Join" && len(joinCall.Args) > 0 {
							checkExpr(joinCall.Args[0])
						}
					}
				}
			}
			return true
		})
	}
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

func importSpecLocalName(spec *ast.ImportSpec, importPath string) string {
	if spec.Name != nil {
		return spec.Name.Name
	}
	return defaultImportName(importPath)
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

	return importAnalysis{
		imported: imported,
		used:     used,
		missing:  missing,
	}, nil
}

func canonicalStdlibImport(importPath string) (string, bool) {
	if stdPath, ok := commonStdlibPackages[importPath]; ok && stdPath != importPath {
		return stdPath, true
	}
	return "", false
}

// NormalizeGoTestImports removes unused standard-library/module-local imports,
// rewrites bare aliases for nested stdlib packages (such as "exec" -> "os/exec"),
// and adds missing common standard-library imports in syntactically valid Go
// test source. Third-party imports are left intact so ValidateGoTest still
// rejects them explicitly.
func NormalizeGoTestImports(filename, content string) (string, bool) {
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
	hasRewrite := false
	for name, importPath := range analysis.imported {
		if !analysis.used[name] && !isThirdPartyImport(importPath) {
			hasUnused = true
		}
		if _, rewrite := canonicalStdlibImport(importPath); rewrite {
			hasRewrite = true
		}
	}
	if !hasUnused && !hasRewrite && len(analysis.missing) == 0 {
		return content, false
	}

	cmap := ast.NewCommentMap(fset, parsed, parsed.Comments)
	var firstImportDecl *ast.GenDecl
	keptDecls := make([]ast.Decl, 0, len(parsed.Decls))
	seenPaths := make(map[string]bool, len(parsed.Imports))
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
				if canonical, rewrite := canonicalStdlibImport(importPath); rewrite {
					importPath = canonical
					imp.Path.Value = strconv.Quote(canonical)
				}
				if seenPaths[importPath] {
					continue
				}
				seenPaths[importPath] = true
				keptSpecs = append(keptSpecs, imp)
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

// validateImports rejects third-party imports, missing standard-library imports,
// and unused imports so frozen planner tests compile cleanly under go vet/test.
func validateImports(file *ast.File) error {
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return fmt.Errorf("invalid import path %s: %w", spec.Path.Value, err)
		}
		if isThirdPartyImport(importPath) {
			return fmt.Errorf("imports non-standard-library package %q; use only the Go standard library", importPath)
		}
		if canonical, wrong := canonicalStdlibImport(importPath); wrong {
			return fmt.Errorf("invalid standard-library import %q; use %q instead", importPath, canonical)
		}
	}

	analysis, err := analyzeImports(file)
	if err != nil {
		return err
	}

	if len(analysis.missing) > 0 {
		names := make([]string, 0, len(analysis.missing))
		for name := range analysis.missing {
			names = append(names, name)
		}
		sort.Strings(names)
		parts := make([]string, 0, len(names))
		for _, name := range names {
			parts = append(parts, fmt.Sprintf("%q (import %q)", name, analysis.missing[name]))
		}
		return fmt.Errorf("references standard-library package without importing it: %s", strings.Join(parts, ", "))
	}

	var unused []string
	for name, importPath := range analysis.imported {
		if !analysis.used[name] {
			unused = append(unused, fmt.Sprintf("%q", importPath))
		}
	}
	if len(unused) > 0 {
		sort.Strings(unused)
		return fmt.Errorf("has unused import(s): %s", strings.Join(unused, ", "))
	}
	return nil
}

func defaultImportName(importPath string) string {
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

func hasIgnoreBuildTag(file *ast.File) bool {
	for _, group := range file.Comments {
		if group.Pos() >= file.Package {
			continue
		}
		for _, comment := range group.List {
			text := strings.TrimSpace(strings.TrimPrefix(comment.Text, "//"))
			if text == "go:build ignore" || text == "+build ignore" {
				return true
			}
		}
	}
	return false
}

// Normalize canonicalizes authoritative task metadata on a decoded contract.
func (c *Contract) Normalize(task Task) bool {
	changed := false
	if c.SchemaVersion != 2 {
		c.SchemaVersion = 2
		changed = true
	}
	if task.TaskID != "" && c.TaskID != task.TaskID {
		c.TaskID = task.TaskID
		changed = true
	}
	if len(c.Requirements) == len(task.Requirements) && len(task.Requirements) > 0 {
		seen := make(map[string]bool, len(c.Requirements))
		unique := true
		for _, req := range c.Requirements {
			if req.ID == "" || seen[req.ID] {
				unique = false
				break
			}
			seen[req.ID] = true
		}
		if unique {
			allCanonical := true
			for i := range task.Requirements {
				if !seen[fmt.Sprintf("R%d", i+1)] {
					allCanonical = false
					break
				}
			}
			if allCanonical {
				for i, text := range task.Requirements {
					id := fmt.Sprintf("R%d", i+1)
					if c.Requirements[i].ID != id || c.Requirements[i].Text != text {
						c.Requirements[i] = Requirement{ID: id, Text: text}
						changed = true
					}
				}
			} else {
				for i, text := range task.Requirements {
					if c.Requirements[i].Text != text {
						c.Requirements[i].Text = text
						changed = true
					}
				}
			}
		}
	}
	return changed
}

type DoerResult struct {
	Status   string   `json:"status"`
	Summary  string   `json:"summary"`
	Edits    []Edit   `json:"edits"`
	CheckIDs []string `json:"check_ids"`
}

type Edit struct {
	BaseRevision string        `json:"base_revision"`
	FilePath     string        `json:"file_path"`
	Replacements []Replacement `json:"replacements"`
}

type Replacement struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (r DoerResult) Validate() error {
	switch r.Status {
	case "ready_for_verification", "blocked", "contract_issue":
	default:
		return fmt.Errorf("unsupported doer status %q", r.Status)
	}
	if r.Summary == "" {
		return fmt.Errorf("doer summary is required")
	}
	if r.Status == "ready_for_verification" && (len(r.Edits) == 0 || len(r.CheckIDs) == 0) {
		return fmt.Errorf("ready doer result requires edits and checks")
	}
	return nil
}
