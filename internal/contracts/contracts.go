package contracts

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
	CheckIDs      []string `json:"check_ids"`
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
		if err := validateTestFilePaths(filename, parsed); err != nil {
			return err
		}
	}
	return nil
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

	isBadPath := func(lit string) bool {
		cleaned := path.Clean(strings.ReplaceAll(lit, `\`, "/"))
		if cleaned == "workspace" || strings.HasPrefix(cleaned, "workspace/") {
			return true
		}
		if cleaned == pkgDir || strings.HasPrefix(cleaned, pkgDir+"/") {
			return true
		}
		return false
	}

	var firstErr error
	checkLit := func(expr ast.Expr) {
		if firstErr != nil {
			return
		}
		basic, ok := expr.(*ast.BasicLit)
		if !ok || basic.Kind != token.STRING {
			return
		}
		val, err := strconv.Unquote(basic.Value)
		if err != nil {
			return
		}
		if isBadPath(val) {
			firstErr = fmt.Errorf("test checks path %q, but go test runs inside %q; use paths relative to the package directory (not prefixed with workspace/ or %s/)", val, pkgDir, pkgDir)
		}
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
			if firstErr != nil {
				return false
			}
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
			case "os.Stat", "os.Lstat", "os.ReadFile", "os.Open", "os.ReadDir", "os.OpenFile", "os.Chdir":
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
		if firstErr != nil {
			return firstErr
		}
	}
	return nil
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

// NormalizeGoTestImports removes unused standard-library/module-local imports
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
