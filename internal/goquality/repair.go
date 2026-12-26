package goquality

import (
	"go/parser"
	"go/scanner"
	"go/token"
	"strings"
)

// RepairMissingParens closes call argument lists left open at a line end, a
// recurring slip in model output. It returns ok only if the result parses.
func RepairMissingParens(content string) (string, bool) {
	const maxRepairs = 8
	for repairs := 0; repairs <= maxRepairs; repairs++ {
		_, err := parser.ParseFile(token.NewFileSet(), "repair.go", content, 0)
		if err == nil {
			return content, repairs > 0
		}
		list, ok := err.(scanner.ErrorList)
		if !ok || !strings.Contains(list[0].Msg, "missing ',' before newline in argument list") {
			break
		}
		offset := list[0].Pos.Offset
		content = content[:offset] + ")" + content[offset:]
	}
	return "", false
}
