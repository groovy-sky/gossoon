package contracts

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/groovy-sky/gossoon/internal/goquality"
)

var compileErrorRe = regexp.MustCompile(`(?m)^(?:vet: )?(?:\./)?([^\s:]+\.go):(\d+):\d+:`)

// zeroValues returns one zero-value expression per result. "*new(T)" is valid
// for every type, so the stub returns normally instead of panicking.
func zeroValues(fset *token.FileSet, content string, results *ast.FieldList) string {
	var values []string
	for _, field := range results.List {
		typ := content[fset.Position(field.Type.Pos()).Offset:fset.Position(field.Type.End()).Offset]
		for range max(len(field.Names), 1) {
			values = append(values, "*new("+typ+")")
		}
	}
	return strings.Join(values, ", ")
}

// stubFailingBodies replaces every function body the compiler rejected. Scaffold
// bodies are placeholders, so only the declarations matter. It reports whether
// anything changed.
func stubFailingBodies(files []ScaffoldFile, compileOutput string) bool {
	badLines := map[string][]int{}
	for _, match := range compileErrorRe.FindAllStringSubmatch(compileOutput, -1) {
		line, err := strconv.Atoi(match[2])
		if err != nil {
			continue
		}
		file := "workspace/" + match[1]
		badLines[file] = append(badLines[file], line)
	}

	changed := false
	for i, file := range files {
		lines := badLines[file.Path]
		if len(lines) == 0 {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, file.Path, file.Content, parser.ParseComments)
		if err != nil {
			continue
		}
		content := file.Content
		// Back to front, so earlier offsets stay valid.
		for j := len(parsed.Decls) - 1; j >= 0; j-- {
			fn, ok := parsed.Decls[j].(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			start, end := fset.Position(fn.Body.Lbrace), fset.Position(fn.Body.Rbrace)
			if !slices.ContainsFunc(lines, func(line int) bool { return line >= start.Line && line <= end.Line }) {
				continue
			}
			body := "{}"
			if fn.Type.Results != nil {
				body = "{\n\treturn " + zeroValues(fset, content, fn.Type.Results) + "\n}"
			}
			content = content[:start.Offset] + body + content[end.Offset+1:]
		}
		if content == file.Content {
			continue
		}
		if cleaned, ok := goquality.NormalizeImports(file.Path, content); ok {
			content = cleaned
		}
		files[i].Content = content
		changed = true
	}
	return changed
}
