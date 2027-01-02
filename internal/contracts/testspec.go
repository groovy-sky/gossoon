package contracts

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/groovy-sky/gossoon/internal/goquality"
)

type StepTestSpec struct {
	SchemaVersion int            `json:"schema_version"`
	Summary       string         `json:"summary"`
	Tests         []TestCaseSpec `json:"tests"`
}

type TestCaseSpec struct {
	Name                string        `json:"name"`
	Kind                string        `json:"kind"`
	Dirs                []string      `json:"dirs,omitempty"`
	Files               []FileCheck   `json:"files,omitempty"`
	CLICases            []CLICaseSpec `json:"cli_cases,omitempty"`
	MinGoFiles          int           `json:"min_go_files,omitempty"`
	MinTestFuncs        int           `json:"min_test_funcs,omitempty"`
	RequireTestPatterns []string      `json:"require_test_patterns,omitempty"`
	Body                string        `json:"body,omitempty"`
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

// SuffixTestNames appends a deterministic per-step suffix (_StepNN) to each
// valid test name in spec so steps targeting the same Go package cannot collide
// on identical function names.
func SuffixTestNames(spec *StepTestSpec, step int) {
	if spec == nil || step <= 0 {
		return
	}
	suffix := fmt.Sprintf("_Step%02d", step)
	limit := 65 - len(suffix) // schema maximum is 65 characters
	for i := range spec.Tests {
		name := spec.Tests[i].Name
		if !validTestFuncNameRe.MatchString(name) || strings.HasSuffix(name, suffix) {
			continue
		}
		if len(name) > limit {
			name = name[:limit]
		}
		spec.Tests[i].Name = name + suffix
	}
}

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
	needsGoAST := false
	needsStrconv := false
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
				return "", fmt.Errorf("cli test %q runs `go run .` in the test's own directory, so it is only valid when package_name is \"main\" (e.g. under cmd/<app>), not %q; use kind \"unit\", \"fs\", or \"pkg\" for this step", tc.Name, pkgName)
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

		case "pkg":
			needsOS = true
			needsStrings = true
			needsGoAST = true
			fnCode, usesStrconv, err := renderPkgTest(tc)
			if err != nil {
				return "", err
			}
			if usesStrconv {
				needsStrconv = true
			}
			funcs = append(funcs, fnCode)

		case "unit":
			fnCode, err := renderUnitTest(tc)
			if err != nil {
				return fnCode, err
			}
			funcs = append(funcs, fnCode)

		default:
			return "", fmt.Errorf("test %q has unsupported kind %q (must be fs, cli, pkg, or unit)", tc.Name, tc.Kind)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\nimport (\n", pkgName)
	if needsGoAST {
		b.WriteString("\t\"go/ast\"\n")
		b.WriteString("\t\"go/parser\"\n")
		b.WriteString("\t\"go/token\"\n")
		b.WriteString("\t\"io/fs\"\n")
		b.WriteString("\t\"path/filepath\"\n")
	}
	if needsOS {
		b.WriteString("\t\"os\"\n")
	}
	if needsExec {
		b.WriteString("\t\"os/exec\"\n")
	}
	if needsStrconv {
		b.WriteString("\t\"strconv\"\n")
	}
	if needsStrings {
		b.WriteString("\t\"strings\"\n")
	}
	b.WriteString("\t\"testing\"\n)\n")
	if layout, ok := layoutOf(spec.Tests, pkgDir); ok {
		encoded, err := json.Marshal(layout)
		if err != nil {
			return "", fmt.Errorf("encode layout: %w", err)
		}
		fmt.Fprintf(&b, "\n%s%s\n", layoutMarker, encoded)
	}
	for _, fn := range funcs {
		b.WriteString("\n")
		b.WriteString(fn)
		b.WriteString("\n")
	}

	rendered := b.String()
	if cleaned, cleanErr := goquality.CleanupSource(cleanTarget, rendered); cleanErr == nil && cleaned.Changed {
		rendered = cleaned.Content
	}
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
	// The test runs inside pkgDir, so "core" in tetris/core means ".", not core/core.
	parts := strings.Split(pkgDir, "/")
	for i := range parts {
		suffix := strings.Join(parts[i:], "/")
		if cleaned == suffix {
			return "."
		}
		if rest, ok := strings.CutPrefix(cleaned, suffix+"/"); ok {
			return rest
		}
	}
	return cleaned
}

// phraseMatcherSrc is inlined into generated tests that check prose (docs and CLI
// output), where exact wording is not behavior: a phrase matches when a single
// line contains all of its words, ignoring case.
const phraseMatcherSrc = `	containsPhrase := func(text, phrase string) bool {
		words := strings.Fields(strings.ToLower(phrase))
		for _, line := range strings.Split(strings.ToLower(text), "\n") {
			found := 0
			for _, word := range words {
				if strings.Contains(line, strings.TrimRight(word, ".,;:!")) {
					found++
				}
			}
			if found == len(words) {
				return true
			}
		}
		return false
	}
`

func isProseFile(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".md" || ext == ".txt"
}

func renderFSTest(tc TestCaseSpec, pkgDir string) (string, bool, error) {
	var b strings.Builder
	usesStrings := false
	fmt.Fprintf(&b, "func %s(t *testing.T) {\n", tc.Name)
	for _, f := range tc.Files {
		if len(f.Contains) > 0 && isProseFile(f.Path) {
			b.WriteString(phraseMatcherSrc)
			break
		}
	}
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
		base := path.Base(strings.ReplaceAll(rel, "\\", "/"))
		if base == "go.mod" || base == "go.sum" {
			return "", false, fmt.Errorf("fs test %q must not assert package-local %q; workspace packages share the repository root module", tc.Name, rel)
		}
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
		matcher := "strings.Contains"
		if isProseFile(rel) {
			matcher = "containsPhrase"
		}
		fmt.Fprintf(&b, "\t\tif !%s(string(%s), want) {\n", matcher, dataVar)
		fmt.Fprintf(&b, "\t\t\tt.Errorf(\"%%q missing expected text %%q\", %s, want)\n", strconv.Quote(rel))
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}
	b.WriteString("}")
	return b.String(), usesStrings, nil
}

// unquoteShellArg removes quotes wrapping a whole argument. The test runs the
// program without a shell, so they would become part of the value.
func unquoteShellArg(arg string) string {
	if len(arg) >= 2 && (arg[0] == '"' || arg[0] == '\'') && strings.IndexByte(arg[1:], arg[0]) == len(arg)-2 {
		return arg[1 : len(arg)-1]
	}
	return arg
}

func renderCLITest(tc TestCaseSpec) (string, bool, error) {
	var b strings.Builder
	usesStrings := false
	fmt.Fprintf(&b, "func %s(t *testing.T) {\n", tc.Name)
	for _, c := range tc.CLICases {
		if len(c.WantContains) > 0 {
			b.WriteString(phraseMatcherSrc)
			break
		}
	}
	for i, c := range tc.CLICases {
		if strings.TrimSpace(c.Name) == "" {
			return "", false, fmt.Errorf("cli test %q case %d has an empty name", tc.Name, i+1)
		}
		cmdArgs := make([]string, 0, len(c.Args)+2)
		cmdArgs = append(cmdArgs, strconv.Quote("run"), strconv.Quote("."))
		for _, arg := range c.Args {
			cmdArgs = append(cmdArgs, strconv.Quote(unquoteShellArg(arg)))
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
			b.WriteString("\t\t\tif !containsPhrase(string(out), want) {\n")
			b.WriteString("\t\t\t\tt.Errorf(\"output missing %q; got %s\", want, out)\n")
			b.WriteString("\t\t\t}\n")
			b.WriteString("\t\t}\n")
		}
		b.WriteString("\t})\n")
	}
	b.WriteString("}")
	return b.String(), usesStrings, nil
}

func renderPkgTest(tc TestCaseSpec) (string, bool, error) {
	minGoFiles := tc.MinGoFiles
	if minGoFiles < 1 {
		minGoFiles = 1
	}
	minTestFuncs := tc.MinTestFuncs
	if minTestFuncs < 1 {
		minTestFuncs = 1
	}
	var patterns []string
	for _, p := range tc.RequireTestPatterns {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}
	usesStrconv := len(patterns) > 0

	var b strings.Builder
	fmt.Fprintf(&b, "func %s(t *testing.T) {\n", tc.Name)
	// Subdirectories count too: the scaffold often places the package below the step directory.
	b.WriteString("\tvar sources []string\n")
	b.WriteString("\terr := filepath.WalkDir(\".\", func(file string, d fs.DirEntry, walkErr error) error {\n")
	b.WriteString("\t\tif walkErr == nil && !d.IsDir() {\n")
	b.WriteString("\t\t\tsources = append(sources, file)\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\treturn walkErr\n")
	b.WriteString("\t})\n")
	b.WriteString("\tif err != nil {\n")
	b.WriteString("\t\tt.Fatalf(\"read package directory: %v\", err)\n")
	b.WriteString("\t}\n")
	b.WriteString("\tfset := token.NewFileSet()\n")
	b.WriteString("\timplFiles := 0\n")
	b.WriteString("\trealTests := 0\n")
	b.WriteString("\tvar skippedTests []string\n")
	if usesStrconv {
		b.WriteString("\tvar testNames []string\n")
	}
	b.WriteString("\tfor _, source := range sources {\n")
	b.WriteString("\t\tname := filepath.Base(source)\n")
	b.WriteString("\t\tif !strings.HasSuffix(name, \".go\") {\n")
	b.WriteString("\t\t\tcontinue\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tif strings.HasPrefix(name, \"step_\") && strings.HasSuffix(name, \"_test.go\") {\n")
	b.WriteString("\t\t\tcontinue\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tparsed, parseErr := parser.ParseFile(fset, source, nil, 0)\n")
	b.WriteString("\t\tif parseErr != nil {\n")
	b.WriteString("\t\t\tt.Fatalf(\"parse %s: %v\", name, parseErr)\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tif !strings.HasSuffix(name, \"_test.go\") {\n")
	b.WriteString("\t\t\tif len(parsed.Decls) > 0 {\n")
	b.WriteString("\t\t\t\timplFiles++\n")
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t\tcontinue\n")
	b.WriteString("\t\t}\n")
	b.WriteString("\t\tfor _, decl := range parsed.Decls {\n")
	b.WriteString("\t\t\tfn, ok := decl.(*ast.FuncDecl)\n")
	b.WriteString("\t\t\tif !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, \"Test\") {\n")
	b.WriteString("\t\t\t\tcontinue\n")
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t\tif fn.Body == nil || len(fn.Body.List) == 0 {\n")
	b.WriteString("\t\t\t\tskippedTests = append(skippedTests, fn.Name.Name)\n")
	b.WriteString("\t\t\t\tcontinue\n")
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t\tif len(fn.Body.List) == 1 {\n")
	b.WriteString("\t\t\t\tif ifStmt, ok := fn.Body.List[0].(*ast.IfStmt); ok && ifStmt.Init == nil && ifStmt.Else == nil {\n")
	b.WriteString("\t\t\t\t\tif id, ok := ifStmt.Cond.(*ast.Ident); ok && id.Name == \"false\" {\n")
	b.WriteString("\t\t\t\t\t\tskippedTests = append(skippedTests, fn.Name.Name)\n")
	b.WriteString("\t\t\t\t\t\tcontinue\n")
	b.WriteString("\t\t\t\t\t}\n")
	b.WriteString("\t\t\t\t}\n")
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t\thasAssert := false\n")
	b.WriteString("\t\t\tast.Inspect(fn.Body, func(n ast.Node) bool {\n")
	b.WriteString("\t\t\t\tcall, ok := n.(*ast.CallExpr)\n")
	b.WriteString("\t\t\t\tif !ok {\n")
	b.WriteString("\t\t\t\t\treturn true\n")
	b.WriteString("\t\t\t\t}\n")
	b.WriteString("\t\t\t\tsel, ok := call.Fun.(*ast.SelectorExpr)\n")
	b.WriteString("\t\t\t\tif !ok {\n")
	b.WriteString("\t\t\t\t\treturn true\n")
	b.WriteString("\t\t\t\t}\n")
	b.WriteString("\t\t\t\tswitch sel.Sel.Name {\n")
	b.WriteString("\t\t\t\tcase \"Error\", \"Errorf\", \"Fatal\", \"Fatalf\", \"Fail\", \"FailNow\", \"Run\":\n")
	b.WriteString("\t\t\t\t\thasAssert = true\n")
	if usesStrconv {
		b.WriteString("\t\t\t\t\tif sel.Sel.Name == \"Run\" && len(call.Args) > 0 {\n")
		b.WriteString("\t\t\t\t\t\tif lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {\n")
		b.WriteString("\t\t\t\t\t\t\tif unq, uErr := strconv.Unquote(lit.Value); uErr == nil {\n")
		b.WriteString("\t\t\t\t\t\t\t\ttestNames = append(testNames, strings.ToLower(unq))\n")
		b.WriteString("\t\t\t\t\t\t\t}\n")
		b.WriteString("\t\t\t\t\t\t}\n")
		b.WriteString("\t\t\t\t\t}\n")
	}
	b.WriteString("\t\t\t\t}\n")
	b.WriteString("\t\t\t\treturn true\n")
	b.WriteString("\t\t\t})\n")
	b.WriteString("\t\t\tif !hasAssert {\n")
	b.WriteString("\t\t\t\tskippedTests = append(skippedTests, fn.Name.Name)\n")
	b.WriteString("\t\t\t\tcontinue\n")
	b.WriteString("\t\t\t}\n")
	b.WriteString("\t\t\trealTests++\n")
	if usesStrconv {
		b.WriteString("\t\t\ttestNames = append(testNames, strings.ToLower(fn.Name.Name))\n")
	}
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tif implFiles < %d {\n", minGoFiles)
	fmt.Fprintf(&b, "\t\tt.Errorf(\"found %%d non-test .go implementation file(s), want at least %d\", implFiles)\n", minGoFiles)
	b.WriteString("\t}\n")
	fmt.Fprintf(&b, "\tif realTests < %d {\n", minTestFuncs)
	b.WriteString("\t\tif len(skippedTests) > 0 {\n")
	fmt.Fprintf(&b, "\t\t\tt.Errorf(\"found %%d runnable non-frozen Test* function(s) with assertions, want at least %d; skipped empty/assertion-less tests: %%v (each Test* function must call t.Error, t.Errorf, t.Fatal, t.Fatalf, t.Fail, t.FailNow, or t.Run; add unit tests in a separate *_test.go file such as core_test.go; do not edit step_*_test.go)\", realTests, skippedTests)\n", minTestFuncs)
	b.WriteString("\t\t} else {\n")
	fmt.Fprintf(&b, "\t\t\tt.Errorf(\"found %%d runnable non-frozen Test* function(s) with assertions, want at least %d (each Test* function must call t.Error, t.Errorf, t.Fatal, t.Fatalf, t.Fail, t.FailNow, or t.Run; add unit tests in a separate *_test.go file such as core_test.go; do not edit step_*_test.go)\", realTests)\n", minTestFuncs)
	b.WriteString("\t\t}\n")
	b.WriteString("\t}\n")
	if usesStrconv {
		quoted := make([]string, 0, len(patterns))
		for _, p := range patterns {
			quoted = append(quoted, strconv.Quote(p))
		}
		b.WriteString("\tnorm := strings.NewReplacer(\" \", \"\", \"_\", \"\", \"-\", \"\")\n")
		fmt.Fprintf(&b, "\tfor _, want := range []string{%s} {\n", strings.Join(quoted, ", "))
		b.WriteString("\t\tneedle := norm.Replace(strings.ToLower(want))\n")
		b.WriteString("\t\tmatched := false\n")
		b.WriteString("\t\tfor _, got := range testNames {\n")
		b.WriteString("\t\t\tif strings.Contains(norm.Replace(got), needle) {\n")
		b.WriteString("\t\t\t\tmatched = true\n")
		b.WriteString("\t\t\t\tbreak\n")
		b.WriteString("\t\t\t}\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t\tif !matched {\n")
		b.WriteString("\t\t\tt.Errorf(\"missing unit test or subtest covering %q (found tests: %v)\", want, testNames)\n")
		b.WriteString("\t\t}\n")
		b.WriteString("\t}\n")
	}
	b.WriteString("}")
	return b.String(), usesStrconv, nil
}

func renderUnitTest(tc TestCaseSpec) (string, error) {
	body := strings.TrimSpace(tc.Body)
	if body == "" {
		return "", fmt.Errorf("unit test %q has an empty body; provide real Go test statements with assertions", tc.Name)
	}
	if unwrapped, ok := unwrapUnitTestBody(body, tc.Name); ok {
		body = unwrapped
	}
	wrapped := fmt.Sprintf("package p\n\nfunc %s(t *testing.T) {\n%s\n}\n", tc.Name, body)
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, tc.Name+".go", wrapped, parser.ParseComments)
	if err != nil && strings.Contains(err.Error(), "illegal rune literal") {
		if fixed, ok := normalizeIllegalRuneLiterals(body); ok {
			candidateBody := fixed
			if unwrapped, unwrappedOK := unwrapUnitTestBody(candidateBody, tc.Name); unwrappedOK {
				candidateBody = unwrapped
			}
			candidateWrapped := fmt.Sprintf("package p\n\nfunc %s(t *testing.T) {\n%s\n}\n", tc.Name, candidateBody)
			candidateFset := token.NewFileSet()
			if candidateParsed, candidateErr := parser.ParseFile(candidateFset, tc.Name+".go", candidateWrapped, parser.ParseComments); candidateErr == nil {
				body = candidateBody
				wrapped = candidateWrapped
				fset = candidateFset
				parsed = candidateParsed
				err = nil
			}
		}
	}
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

func unwrapUnitTestBody(body, wantName string) (string, bool) {
	trimmed := strings.TrimSpace(body)
	var src string
	switch {
	case strings.HasPrefix(trimmed, "package "):
		src = trimmed
	case strings.HasPrefix(trimmed, "func "):
		src = "package p\n" + trimmed
	default:
		return body, false
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "unit.go", src, parser.ParseComments)
	if err != nil {
		return body, false
	}
	var fallback *ast.FuncDecl
	var matched *ast.FuncDecl
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil {
			continue
		}
		if fn.Name.Name == wantName {
			matched = fn
			break
		}
		if fallback == nil && strings.HasPrefix(fn.Name.Name, "Test") {
			fallback = fn
		}
	}
	if matched == nil {
		matched = fallback
	}
	if matched == nil {
		return body, false
	}
	start := fset.Position(matched.Body.Lbrace).Offset + 1
	end := fset.Position(matched.Body.Rbrace).Offset
	if start < 0 || end < start || end > len(src) {
		return body, false
	}
	inner := strings.TrimSpace(src[start:end])
	if inner == "" {
		return body, false
	}
	return inner, true
}

// normalizeIllegalRuneLiterals converts invalid multi-character single-quoted
// literals (such as '\x1b[C' or 'left') into valid Go double-quoted string
// literals while leaving valid single-character rune literals, comments, and
// string literals untouched.
func normalizeIllegalRuneLiterals(src string) (string, bool) {
	var b strings.Builder
	b.Grow(len(src) + 16)
	changed := false
	for i := 0; i < len(src); {
		ch := src[i]
		// Line comment
		if ch == '/' && i+1 < len(src) && src[i+1] == '/' {
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				b.WriteString(src[i:])
				break
			}
			b.WriteString(src[i : i+end+1])
			i += end + 1
			continue
		}
		// Block comment
		if ch == '/' && i+1 < len(src) && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				b.WriteString(src[i:])
				break
			}
			b.WriteString(src[i : i+2+end+2])
			i += 2 + end + 2
			continue
		}
		// Raw string literal
		if ch == '`' {
			end := strings.IndexByte(src[i+1:], '`')
			if end < 0 {
				b.WriteString(src[i:])
				break
			}
			b.WriteString(src[i : i+1+end+1])
			i += 1 + end + 1
			continue
		}
		// Double-quoted string literal
		if ch == '"' {
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == '"' {
					j++
					break
				}
				if src[j] == '\n' {
					break
				}
				j++
			}
			b.WriteString(src[i:j])
			i = j
			continue
		}
		// Single-quoted rune literal candidate
		if ch == '\'' {
			j := i + 1
			closed := false
			for j < len(src) {
				if src[j] == '\\' && j+1 < len(src) {
					j += 2
					continue
				}
				if src[j] == '\'' {
					j++
					closed = true
					break
				}
				if src[j] == '\n' {
					break
				}
				j++
			}
			lit := src[i:j]
			if closed {
				if _, err := strconv.Unquote(lit); err != nil {
					inner := lit[1 : len(lit)-1]
					converted := singleQuoteInnerToDoubleQuote(inner)
					candidate := `"` + converted + `"`
					if _, qErr := strconv.Unquote(candidate); qErr == nil {
						b.WriteString(candidate)
						changed = true
						i = j
						continue
					}
				}
			}
			b.WriteString(lit)
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String(), changed
}

func singleQuoteInnerToDoubleQuote(inner string) string {
	var b strings.Builder
	b.Grow(len(inner))
	for i := 0; i < len(inner); {
		if inner[i] == '\\' && i+1 < len(inner) {
			if inner[i+1] == '\'' {
				b.WriteByte('\'')
			} else {
				b.WriteByte('\\')
				b.WriteByte(inner[i+1])
			}
			i += 2
			continue
		}
		if inner[i] == '"' {
			b.WriteString(`\"`)
			i++
			continue
		}
		b.WriteByte(inner[i])
		i++
	}
	return b.String()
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
