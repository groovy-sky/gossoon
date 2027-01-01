package gotestaudit

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

type FileInfo struct {
	Path    string
	Content *ast.File
	IsTest  bool
}

type Scanner struct {
	ExcludePrefix string
}

func NewScanner(excludePrefix string) *Scanner {
	return &Scanner{ExcludePrefix: excludePrefix}
}

func (s *Scanner) ScanDirectory(dir string) ([]FileInfo, error) {
	var files []FileInfo
	fset := token.NewFileSet()

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}

		// Check prefix exclusion
		if s.ExcludePrefix != "" && strings.HasPrefix(filepath.Base(path), s.ExcludePrefix) {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("failed to parse %s: %w", path, err)
		}

		isTest := strings.HasSuffix(path, "_test.go")
		files = append(files, FileInfo{
			Path:    path,
			Content: f,
			IsTest:  isTest,
		})

		return nil
	})

	if err != nil {
		return nil, err
	}

	return files, nil
}
