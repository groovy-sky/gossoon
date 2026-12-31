// Package skeleton turns a design of a Go program into files with stub bodies
// and example tests. The design comes from a model; every file is written by
// this package, so the result is valid Go whenever the declarations are.
package skeleton

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Spec is the design of a program.
type Spec struct {
	Design    string     `json:"design"`
	Package   string     `json:"package"`
	CLI       bool       `json:"cli"`
	Types     []Type     `json:"types"`
	Functions []Function `json:"functions"`
	Examples  []Example  `json:"examples"`
}

type Type struct {
	File        string `json:"file"`
	Declaration string `json:"declaration"`
	Doc         string `json:"doc"`
}

type Function struct {
	File      string `json:"file"`
	Signature string `json:"signature"`
	Doc       string `json:"doc"`
}

// Example is a scenario: statements, and expressions with their expected results.
type Example struct {
	Name  string `json:"name"`
	Steps []Step `json:"steps"`
}

type Step struct {
	Code string `json:"code"`
	Want string `json:"want"`
}

const runSignature = "func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int"

var (
	packageRe = regexp.MustCompile(`^[a-z][a-z0-9]{0,30}$`)
	fileRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)
)

// forbidden imports would let an example or a stub reach outside the program.
var forbidden = []string{"os/exec", "syscall", "unsafe", "plugin"}

// Render returns the files of the skeleton, keyed by slash-separated path.
// The error lists every problem, so that it can be sent back to the model.
func Render(spec Spec) (map[string]string, error) {
	if !packageRe.MatchString(spec.Package) || spec.Package == "main" || token.IsKeyword(spec.Package) {
		return nil, fmt.Errorf(`"package" must be one lowercase word other than main, got %q`, spec.Package)
	}
	var problems []error
	bad := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	files := map[string]*strings.Builder{}
	add := func(name, doc, code string) {
		name = strings.TrimSuffix(strings.TrimSpace(name), ".go")
		if !fileRe.MatchString(name) || strings.HasSuffix(name, "_test") {
			bad("file name %q must be lowercase letters, digits or _, and not end in _test", name)
			return
		}
		if files[name] == nil {
			files[name] = &strings.Builder{}
		}
		files[name].WriteString("\n" + comment(doc) + code + "\n")
	}

	declared := map[string]bool{}
	types := map[string]bool{}
	for _, t := range spec.Types {
		names, err := declaredNames(t.Declaration)
		if err != nil {
			bad("declaration %q: %v", t.Declaration, err)
			continue
		}
		for _, name := range names {
			if declared[name] {
				bad("%s is declared twice", name)
			}
			declared[name], types[name] = true, true
		}
		add(t.File, t.Doc, strings.TrimSpace(t.Declaration))
	}

	functions := spec.Functions
	if spec.CLI {
		// The entry point is fixed, so the model cannot get it wrong.
		run := Function{File: "run", Signature: runSignature,
			Doc: "Run executes the command and returns its exit code: 0 on success."}
		functions = []Function{run}
		for _, f := range spec.Functions {
			if fn, err := parseSignature(f.Signature); err == nil && fn.Recv == nil &&
				(fn.Name.Name == "Run" || fn.Name.Name == "main") {
				if fn.Name.Name == "Run" && strings.TrimSpace(f.Doc) != "" {
					functions[0].Doc += "\n" + f.Doc
				}
				continue
			}
			functions = append(functions, f)
		}
	}
	for i, f := range functions {
		fn, err := parseSignature(f.Signature)
		if err != nil {
			bad("signature %q: %v", f.Signature, err)
			continue
		}
		name := fn.Name.Name
		if fn.Recv != nil {
			receiver := receiverName(fn)
			if !types[receiver] {
				bad("signature %q: receiver type %q is not in \"types\"", f.Signature, receiver)
			}
			name = receiver + "." + name
		}
		if declared[name] {
			bad("%s is declared twice", name)
		}
		declared[name] = true
		code, err := stub(fn)
		if err != nil {
			bad("signature %q: %v", f.Signature, err)
			continue
		}
		// A stub that returns 0 would pass examples that expect success.
		if spec.CLI && i == 0 {
			code = strings.Replace(code, "return *new(int)", "return -1", 1)
		}
		add(f.File, f.Doc, code)
	}

	test, err := renderExamples(spec)
	if err != nil {
		problems = append(problems, err)
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}

	out := map[string]string{"go.mod": "module local/" + spec.Package + "\n\ngo 1.24\n"}
	sources := map[string]string{"examples_test.go": test}
	for name, body := range files {
		sources[name+".go"] = "package " + spec.Package + "\n" + body.String()
	}
	for name, source := range sources {
		full := path.Join(spec.Package, name)
		source, err := addImports(source, declared)
		if err != nil {
			return nil, fmt.Errorf("%s is not valid Go: %w", full, err)
		}
		formatted, err := format.Source([]byte(source))
		if err != nil {
			return nil, fmt.Errorf("%s is not valid Go: %w", full, err)
		}
		if err := checkImports(full, formatted); err != nil {
			return nil, err
		}
		out[full] = string(formatted)
	}
	if spec.CLI {
		out["cmd/"+spec.Package+"/main.go"] = fmt.Sprintf("package main\n\nimport (\n\t\"os\"\n\n\t\"local/%[1]s/%[1]s\"\n)\n\n"+
			"func main() {\n\tos.Exit(%[1]s.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))\n}\n", spec.Package)
	}
	return out, nil
}

func comment(doc string) string {
	doc = strings.TrimSpace(doc)
	if doc == "" {
		return ""
	}
	return "// " + strings.ReplaceAll(doc, "\n", "\n// ") + "\n"
}

// declaredNames returns what a type, const or var declaration declares.
func declaredNames(declaration string) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+declaration, 0)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok == token.IMPORT {
			return nil, errors.New("only type, const and var declarations are allowed here")
		}
		for _, spec := range gen.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				names = append(names, s.Name.Name)
			case *ast.ValueSpec:
				for _, id := range s.Names {
					if id.Name != "_" {
						names = append(names, id.Name)
					}
				}
			}
		}
	}
	if len(names) == 0 {
		return nil, errors.New("nothing is declared")
	}
	return names, nil
}

// parseSignature accepts a signature with or without a body.
func parseSignature(signature string) (*ast.FuncDecl, error) {
	signature = strings.TrimSpace(signature)
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+signature, 0)
	if err != nil {
		return nil, err
	}
	if len(file.Decls) != 1 {
		return nil, errors.New("expected exactly one function")
	}
	fn, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok {
		return nil, errors.New("not a function signature")
	}
	fn.Body = nil
	return fn, nil
}

func receiverName(fn *ast.FuncDecl) string {
	expr := fn.Recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch generic := expr.(type) {
	case *ast.IndexExpr:
		expr = generic.X
	case *ast.IndexListExpr:
		expr = generic.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

// stub writes the function with a body that compiles for any result types:
// zero values, and an error where one is expected.
func stub(fn *ast.FuncDecl) (string, error) {
	var head bytes.Buffer
	if err := printer.Fprint(&head, token.NewFileSet(), fn); err != nil {
		return "", err
	}
	var results []string
	if fn.Type.Results != nil {
		for _, field := range fn.Type.Results.List {
			var kind bytes.Buffer
			if err := printer.Fprint(&kind, token.NewFileSet(), field.Type); err != nil {
				return "", err
			}
			value := "*new(" + kind.String() + ")"
			if kind.String() == "error" {
				value = `errors.New("not implemented")`
			}
			for range max(1, len(field.Names)) {
				results = append(results, value)
			}
		}
	}
	body := "// TODO: implement"
	if len(results) > 0 {
		body += "\nreturn " + strings.Join(results, ", ")
	}
	return head.String() + " {\n" + body + "\n}", nil
}

const testHelper = `
// show joins results for comparison. A trailing nil error is left out.
func show(values ...any) string {
	if n := len(values); n > 0 && values[n-1] == nil {
		values = values[:n-1]
	}
	if len(values) == 0 {
		return "ok"
	}
	if _, failed := values[len(values)-1].(error); failed {
		return "error"
	}
	return strings.TrimSpace(fmt.Sprintln(values...))
}
`

func renderExamples(spec Spec) (string, error) {
	var b strings.Builder
	var problems []error
	// Imports other than these are added from what the examples use.
	b.WriteString("package " + spec.Package + "\n\nimport (\n\"fmt\"\n\"strings\"\n\"testing\"\n)\n" + testHelper)
	b.WriteString("\nfunc TestExamples(t *testing.T) {\n")
	for _, example := range spec.Examples {
		fmt.Fprintf(&b, "t.Run(%q, func(t *testing.T) {\ndir := t.TempDir()\n_ = dir\n", example.Name)
		for _, step := range example.Steps {
			code := strings.TrimSpace(step.Code)
			if step.Want == "" {
				names, err := statementNames(code)
				if err != nil {
					problems = append(problems, fmt.Errorf("example %q: step %q is not a Go statement: %v", example.Name, code, err))
					continue
				}
				b.WriteString(code + "\n")
				for _, name := range names {
					b.WriteString("_ = " + name + "\n")
				}
				continue
			}
			if _, err := parser.ParseExpr(code); err != nil {
				problems = append(problems, fmt.Errorf("example %q: step %q has a \"want\", so it must be one expression", example.Name, code))
				continue
			}
			fmt.Fprintf(&b, "if got := show(%s); got != %q {\nt.Errorf(\"%%s = %%q, want %%q\", %s, got, %q)\n}\n",
				code, step.Want, strconv.Quote(code), step.Want)
		}
		b.WriteString("})\n")
	}
	b.WriteString("}\n")
	return b.String(), errors.Join(problems...)
}

// statementNames checks that code is Go statements and returns the variables it
// declares, so that unused ones do not stop the test from compiling.
func statementNames(code string) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() {\n"+code+"\n}", 0)
	if err != nil {
		return nil, err
	}
	if len(file.Decls) != 1 {
		return nil, errors.New("expected statements only")
	}
	var names []string
	collect := func(exprs ...ast.Expr) {
		for _, expr := range exprs {
			if id, ok := expr.(*ast.Ident); ok && id.Name != "_" {
				names = append(names, id.Name)
			}
		}
	}
	for _, statement := range file.Decls[0].(*ast.FuncDecl).Body.List {
		switch s := statement.(type) {
		case *ast.AssignStmt:
			if s.Tok == token.DEFINE {
				collect(s.Lhs...)
			}
		case *ast.DeclStmt:
			for _, spec := range s.Decl.(*ast.GenDecl).Specs {
				if value, ok := spec.(*ast.ValueSpec); ok {
					for _, id := range value.Names {
						collect(id)
					}
				}
			}
		}
	}
	return names, nil
}

func checkImports(name string, source []byte) error {
	file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.ImportsOnly)
	if err != nil {
		return err
	}
	var found []string
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		if slices.Contains(forbidden, imported) {
			found = append(found, imported)
		}
	}
	if len(found) > 0 {
		sort.Strings(found)
		return fmt.Errorf("%s must not use %s", name, strings.Join(found, ", "))
	}
	return nil
}
