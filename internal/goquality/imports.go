package goquality

import (
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// AddLocalImports imports sibling packages that a workspace file refers to by
// name without importing them, and completes sibling import paths written
// without the module prefix (such as "rpn/core"). Only packages under the
// file's own top-level project directory are considered, and a missing import is
// added only when the name is unambiguous.
func AddLocalImports(workspaceRoot, relPath, importPrefix, content string) (string, bool) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, content, parser.ParseComments)
	if err != nil {
		return content, false
	}
	imported := map[string]bool{}
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return content, false
		}
		imported[importSpecLocalName(spec, importPath)] = true
	}
	referenced := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.IsExported() {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && !imported[id.Name] {
				referenced[id.Name] = true
			}
		}
		return true
	})

	project, _, _ := strings.Cut(relPath, "/")
	fileDir := path.Dir(relPath)
	dirs := map[string]map[string]bool{}
	packageDirs := map[string]bool{}
	declared := map[string]bool{}
	_ = filepath.WalkDir(filepath.Join(workspaceRoot, project), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return nil
		}
		rel, err := filepath.Rel(workspaceRoot, p)
		if err != nil {
			return nil
		}
		dir := path.Dir(filepath.ToSlash(rel))
		// Other packages' test files cannot be imported.
		if dir != fileDir && strings.HasSuffix(p, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if err != nil {
			return nil
		}
		if dir == fileDir {
			// A package-level identifier in the same package is not an import.
			for name := range parsed.Scope.Objects {
				declared[name] = true
			}
			return nil
		}
		if name := parsed.Name.Name; name != "main" {
			if dirs[name] == nil {
				dirs[name] = map[string]bool{}
			}
			dirs[name][dir] = true
			packageDirs[dir] = true
		}
		return nil
	})

	// Complete shortened paths back to front, so earlier offsets stay valid.
	updated := content
	for i := len(file.Imports) - 1; i >= 0; i-- {
		spec := file.Imports[i]
		short, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		if short = strings.TrimPrefix(short, "workspace/"); !packageDirs[short] {
			continue
		}
		start, end := fset.Position(spec.Path.Pos()).Offset, fset.Position(spec.Path.End()).Offset
		updated = updated[:start] + strconv.Quote(path.Join(importPrefix, short)) + updated[end:]
	}

	var imports []string
	for name := range referenced {
		if declared[name] || len(dirs[name]) != 1 {
			continue
		}
		for dir := range dirs[name] {
			imports = append(imports, "import "+strconv.Quote(path.Join(importPrefix, dir)))
		}
	}
	if len(imports) > 0 {
		sort.Strings(imports)
		// The package clause precedes every import, so its offset has not moved.
		end := fset.Position(file.Name.End()).Offset
		updated = updated[:end] + "\n\n" + strings.Join(imports, "\n") + updated[end:]
	}
	if updated == content {
		return content, false
	}
	formatted, err := format.Source([]byte(updated))
	if err != nil {
		return content, false
	}
	return string(formatted), true
}
