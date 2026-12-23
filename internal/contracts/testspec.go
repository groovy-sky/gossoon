package contracts

import (
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"
)

type StepTestSpec struct {
	SchemaVersion int            `json:"schema_version"`
	Summary       string         `json:"summary"`
	Tests         []TestCaseSpec `json:"tests"`
}

type TestCaseSpec struct {
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	Dirs     []string      `json:"dirs,omitempty"`
	Files    []FileCheck   `json:"files,omitempty"`
	CLICases []CLICaseSpec `json:"cli_cases,omitempty"`
	Body     string        `json:"body,omitempty"`
}

type FileCheck struct {
	Path     string   `json:"path"`
	Contains []string `json:"contains,omitempty"`
}

type CLICaseSpec struct {
	Name            string   `json:"name"`
	Args            []string `json:"args"`
	WantNonZeroExit bool     `json:"want_nonzero_exit,omitempty"`
	WantContains    []string `json:"want_contains,omitempty"`
}

var validTestFuncNameRe = regexp.MustCompile(`^Test[A-Z][A-Za-z0-9_]{1,60}$`)

// RenderStepTest deterministically generates, normalizes, formats, and
// validates a Go *_test.go file from a structured StepTestSpec.
func RenderStepTest(spec StepTestSpec, targetRepoPath, pkgName string) (string, error) {
	if spec.SchemaVersion != 1 {
		return "", fmt.Errorf("unsupported step test spec schema_version %d", spec.SchemaVersion)
	}
	if strings.TrimSpace(spec.Summary) == "" {
		return "", fmt.Errorf("step test spec summary is required")
	}
	if len(spec.Tests) == 0 {
		return "", fmt.Errorf("step test spec requires at least one test")
	}

	cleanTarget := path.Clean(strings.ReplaceAll(targetRepoPath, `\`, "/"))
	pkgDir := path.Dir(strings.TrimPrefix(cleanTarget, "workspace/"))
	if path.Base(path.Dir(path.Dir(cleanTarget))) == "cmd" {
		pkgName = "main"
	}
	if strings.TrimSpace(pkgName) == "" {
		pkgName = "main"
	}

	seenNames := make(map[string]bool, len(spec.Tests))
	needsOS := false
	needsExec := false
	needsStrings := false
	var funcs []string

	for i, tc := range spec.Tests {
		if !validTestFuncNameRe.MatchString(tc.Name) {
			return "", fmt.Errorf("test %d has invalid Go test name %q (must match ^Test[A-Z][A-Za-z0-9_]+$)", i+1, tc.Name)
		}
		if seenNames[tc.Name] {
			return "", fmt.Errorf("duplicate test name %q", tc.Name)
		}
		seenNames[tc.Name] = true

		switch tc.Kind {
		case "fs":
			if len(tc.Dirs) == 0 && len(tc.Files) == 0 {
				return "", fmt.Errorf("fs test %q must specify at least one entry in dirs or files", tc.Name)
			}
			needsOS = true
			fnCode, usesStrings, err := renderFSTest(tc, pkgDir)
			if err != nil {
				return "", err
			}
			if usesStrings {
				needsStrings = true
			}
			funcs = append(funcs, fnCode)

		case "cli":
			if pkgName != "main" {
				return "", fmt.Errorf("cli test %q runs `go run .` in the test's own directory, so it is only valid when package_name is \"main\" (e.g. under cmd/<app>), not %q; use kind \"fs\" or \"unit\" for this step", tc.Name, pkgName)
			}
			if len(tc.CLICases) == 0 {
				return "", fmt.Errorf("cli test %q must specify at least one entry in cli_cases", tc.Name)
			}
			needsExec = true
			fnCode, usesStrings, err := renderCLITest(tc)
			if err != nil {
				return "", err
			}
			if usesStrings {
				needsStrings = true
			}
			funcs = append(funcs, fnCode)

		case "unit":
			fnCode, err := renderUnitTest(tc)
			if err != nil {
				return fnCode, err
			}
			funcs = append(funcs, fnCode)

		default:
			return "", fmt.Errorf("test %q has unsupported kind %q (must be fs, cli, or unit)", tc.Name, tc.Kind)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkgName)
	if needsOS {
		b.WriteString("\t\"os\"\n")
	}
	if needsExec {
		b.WriteString("\t\"os/exec\"\n")
	}
	if needsStrings {
		b.WriteString("\t\"strings\"\n")
	}
	b.WriteString("\t\"testing\"\n)\n")
	for _, fn := range funcs {
		b.WriteString("\n")
		b.WriteString(fn)
		b.WriteString("\n")
	}

	rendered := b.String()
	if normalized, ok := NormalizeGoTestImports(cleanTarget, rendered); ok {
		rendered = normalized
	}
	if normalized, ok := NormalizeGoTestPaths(cleanTarget, rendered); ok {
		rendered = normalized
	}
	formatted, err := format.Source([]byte(rendered))
	if err != nil {
		return "", fmt.Errorf("rendered Go test has invalid syntax: %w", err)
	}
	finalSource := string(formatted)
	if err := ValidateGoTest(cleanTarget, finalSource); err != nil {
		return finalSource, fmt.Errorf("rendered Go test failed validation: %w", err)
	}
	return finalSource, nil
}

func normalizeSpecPath(raw, pkgDir string) string {
	trimmed := strings.TrimSpace(raw)
	if pkgDir != "" && pkgDir != "." && pkgDir != "/" && isBadTestPath(trimmed, pkgDir) {
		return relativeTestPath(trimmed, pkgDir)
	}
	cleaned := path.Clean(strings.ReplaceAll(trimmed, `\`, "/"))
	if cleaned == "" {
		return "."
	}
	return cleaned
}

func renderFSTest(tc TestCaseSpec, pkgDir string) (string, bool, error) {
	var b strings.Builder
	usesStrings := false
	fmt.Fprintf(&b, "func %s(t *testing.T) {\n", tc.Name)
	if len(tc.Dirs) > 0 {
		dirs := make([]string, 0, len(tc.Dirs))
		for _, d := range tc.Dirs {
			if strings.TrimSpace(d) == "" {
				return "", false, fmt.Errorf("fs test %q contains an empty directory path", tc.Name)
			}
			dirs = append(dirs, strconv.Quote(normalizeSpecPath(d, pkgDir)))
		}
		fmt.Fprintf(&b, "\tfor _, dir := range []string{%s} {\n", strings.Join(dirs, ", "))
		b.WriteString("\t\tinfo, err := os.Stat(dir)\n")
		b.WriteString("\t\tif err != nil {\n")
		b.WriteString("\t\t\tt.Fatalf(\"expected directory %q: %v\", dir, err)\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t\tif !info.IsDir() {\n")
		b.WriteString("\t\t\tt.Fatalf(\"expected %q to be a directory\", dir)\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}
	for i, f := range tc.Files {
		if strings.TrimSpace(f.Path) == "" {
			return "", false, fmt.Errorf("fs test %q file %d has an empty path", tc.Name, i+1)
		}
		rel := normalizeSpecPath(f.Path, pkgDir)
		if len(f.Contains) == 0 {
			fmt.Fprintf(&b, "\tif _, err := os.Stat(%s); err != nil {\n", strconv.Quote(rel))
			fmt.Fprintf(&b, "\t\tt.Fatalf(\"expected file %%q: %%v\", %s, err)\n", strconv.Quote(rel))
			b.WriteString("\t}\n")
			continue
		}
		usesStrings = true
		dataVar := fmt.Sprintf("data%d", i+1)
		errVar := fmt.Sprintf("err%d", i+1)
		fmt.Fprintf(&b, "\t%s, %s := os.ReadFile(%s)\n", dataVar, errVar, strconv.Quote(rel))
		fmt.Fprintf(&b, "\tif %s != nil {\n", errVar)
		fmt.Fprintf(&b, "\t\tt.Fatalf(\"read %%q: %%v\", %s, %s)\n", strconv.Quote(rel), errVar)
		b.WriteString("\t}\n")
		wants := make([]string, 0, len(f.Contains))
		for _, w := range f.Contains {
			wants = append(wants, strconv.Quote(w))
		}
		fmt.Fprintf(&b, "\tfor _, want := range []string{%s} {\n", strings.Join(wants, ", "))
		fmt.Fprintf(&b, "\t\tif !strings.Contains(string(%s), want) {\n", dataVar)
		fmt.Fprintf(&b, "\t\t\tt.Errorf(\"%%q missing expected text %%q\", %s, want)\n", strconv.Quote(rel))
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}
	b.WriteString("}")
	return b.String(), usesStrings, nil
}

func renderCLITest(tc TestCaseSpec) (string, bool, error) {
	var b strings.Builder
	usesStrings := false
	fmt.Fprintf(&b, "func %s(t *testing.T) {\n", tc.Name)
	for i, c := range tc.CLICases {
		if strings.TrimSpace(c.Name) == "" {
			return "", false, fmt.Errorf("cli test %q case %d has an empty name", tc.Name, i+1)
		}
		cmdArgs := make([]string, 0, len(c.Args)+2)
		cmdArgs = append(cmdArgs, strconv.Quote("run"), strconv.Quote("."))
		for _, arg := range c.Args {
			cmdArgs = append(cmdArgs, strconv.Quote(arg))
		}
		fmt.Fprintf(&b, "\tt.Run(%s, func(t *testing.T) {\n", strconv.Quote(c.Name))
		fmt.Fprintf(&b, "\t\tcmd := exec.Command(\"go\", %s)\n", strings.Join(cmdArgs, ", "))
		b.WriteString("\t\tout, err := cmd.CombinedOutput()\n")
		if c.WantNonZeroExit {
			b.WriteString("\t\tif err == nil {\n")
			b.WriteString("\t\t\tt.Fatalf(\"expected non-zero exit status, got success; output=%s\", out)\n")
			b.WriteString("\t\t}\n")
		} else {
			b.WriteString("\t\tif err != nil {\n")
			b.WriteString("\t\t\tt.Fatalf(\"command failed: %v; output=%s\", err, out)\n")
			b.WriteString("\t\t}\n")
		}
		if len(c.WantContains) > 0 {
			usesStrings = true
			wants := make([]string, 0, len(c.WantContains))
			for _, w := range c.WantContains {
				wants = append(wants, strconv.Quote(w))
			}
			fmt.Fprintf(&b, "\t\tfor _, want := range []string{%s} {\n", strings.Join(wants, ", "))
			b.WriteString("\t\t\tif !strings.Contains(string(out), want) {\n")
			b.WriteString("\t\t\t\tt.Errorf(\"output missing %q; got %s\", want, out)\n")
			b.WriteString("\t\t\t}\n")
			b.WriteString("\t\t}\n")
		}
		b.WriteString("\t})\n")
	}
	b.WriteString("}")
	return b.String(), usesStrings, nil
}

func renderUnitTest(tc TestCaseSpec) (string, error) {
	body := strings.TrimSpace(tc.Body)
	if body == "" {
		return "", fmt.Errorf("unit test %q has an empty body; provide real Go test statements with assertions", tc.Name)
	}
	wrapped := fmt.Sprintf("package p\n\nfunc %s(t *testing.T) {\n%s\n}\n", tc.Name, body)
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, tc.Name+".go", wrapped, parser.ParseComments)
	if err != nil {
		hint := ""
		if strings.Contains(err.Error(), "illegal rune literal") {
			hint = ` (in Go, single quotes '...' hold only a single character/rune; use double quotes "..." for multi-character strings such as "\x1b[C")`
		}
		return wrapped, fmt.Errorf("unit test %q body has invalid Go syntax: %w%s", tc.Name, err, hint)
	}
	fn, ok := parsed.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Body == nil || len(fn.Body.List) == 0 {
		return "", fmt.Errorf("unit test %q body contains no executable statements", tc.Name)
	}
	if isPlaceholderBody(fn.Body.List) {
		return "", fmt.Errorf("unit test %q is a placeholder (if false); write real assertions against the package behavior", tc.Name)
	}
	if shadowsTestParam(fn.Body) {
		return "", fmt.Errorf("unit test %q declares or assigns local variable \"t\", which conflicts with the \"t *testing.T\" parameter; rename that variable (e.g. \"item\", \"got\", or \"v\")", tc.Name)
	}
	if !hasTestAssertionOrSubtest(fn.Body) {
		return "", fmt.Errorf("unit test %q has no assertions; call t.Errorf, t.Fatalf, or t.Run", tc.Name)
	}
	return fmt.Sprintf("func %s(t *testing.T) {\n%s\n}", tc.Name, body), nil
}

func shadowsTestParam(body *ast.BlockStmt) bool {
	shadowed := false
	ast.Inspect(body, func(n ast.Node) bool {
		if shadowed {
			return false
		}
		switch node := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range node.Lhs {
				if ident, ok := lhs.(*ast.Ident); ok && ident.Name == "t" {
					shadowed = true
					return false
				}
			}
		case *ast.ValueSpec:
			for _, name := range node.Names {
				if name != nil && name.Name == "t" {
					shadowed = true
					return false
				}
			}
		case *ast.RangeStmt:
			if ident, ok := node.Key.(*ast.Ident); ok && ident.Name == "t" {
				shadowed = true
				return false
			}
			if ident, ok := node.Value.(*ast.Ident); ok && ident.Name == "t" {
				shadowed = true
				return false
			}
		}
		return true
	})
	return shadowed
}

func isPlaceholderBody(stmts []ast.Stmt) bool {
	if len(stmts) != 1 {
		return false
	}
	ifStmt, ok := stmts[0].(*ast.IfStmt)
	if !ok || ifStmt.Init != nil || ifStmt.Else != nil {
		return false
	}
	ident, ok := ifStmt.Cond.(*ast.Ident)
	return ok && ident.Name == "false"
}

func hasTestAssertionOrSubtest(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow", "Run", "Helper":
			found = true
			return false
		}
		return true
	})
	return found
}
