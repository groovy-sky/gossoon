package skeleton

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// stdlib maps package names to import paths, as known to the installed Go.
var stdlib = sync.OnceValues(func() (map[string]string, error) {
	output, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		return nil, fmt.Errorf("go list std: %w", err)
	}
	index := map[string]string{}
	for _, p := range strings.Fields(string(output)) {
		if strings.HasPrefix(p, "vendor/") || strings.Contains(p, "internal") {
			continue
		}
		name := path.Base(p)
		if old, seen := index[name]; !seen || strings.Count(p, "/") < strings.Count(old, "/") {
			index[name] = p
		}
	}
	// The names that several packages share.
	index["rand"], index["template"] = "math/rand", "text/template"
	if len(index) == 0 {
		return nil, errors.New("go list std returned nothing")
	}
	return index, nil
})

// addImports imports the standard packages that source refers to. Names declared
// by the program itself are left alone.
func addImports(source string, declared map[string]bool) (string, error) {
	index, err := stdlib()
	if err != nil {
		return "", err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", source, 0)
	if err != nil {
		return "", err
	}
	imported := map[string]bool{}
	for _, spec := range file.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return "", err
		}
		imported[p] = true
	}
	needed := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if selector, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := selector.X.(*ast.Ident); ok && id.Obj == nil && !declared[id.Name] {
				if p, known := index[id.Name]; known && !imported[p] {
					needed[p] = true
				}
			}
		}
		return true
	})
	if len(needed) == 0 {
		return source, nil
	}
	lines := make([]string, 0, len(needed))
	for p := range needed {
		lines = append(lines, "import "+strconv.Quote(p))
	}
	sort.Strings(lines)
	end := fset.Position(file.Name.End()).Offset
	return source[:end] + "\n\n" + strings.Join(lines, "\n") + source[end:], nil
}
