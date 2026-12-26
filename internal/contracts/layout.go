package contracts

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// layoutMarker tags a generated test that only checks folders and documentation,
// so the controller can satisfy it without a model.
const layoutMarker = "// gossoon:layout "

// Layout lists paths relative to the directory of the test that checks them.
type Layout struct {
	Dirs []string    `json:"dirs,omitempty"`
	Docs []FileCheck `json:"docs,omitempty"`
}

func layoutOf(tests []TestCaseSpec, pkgDir string) (Layout, bool) {
	var layout Layout
	for _, tc := range tests {
		if tc.Kind != "fs" {
			return Layout{}, false
		}
		for _, dir := range tc.Dirs {
			layout.Dirs = append(layout.Dirs, normalizeSpecPath(dir, pkgDir))
		}
		for _, file := range tc.Files {
			rel := normalizeSpecPath(file.Path, pkgDir)
			if !isProseFile(rel) {
				return Layout{}, false
			}
			layout.Docs = append(layout.Docs, FileCheck{Path: rel, Contains: file.Contains})
		}
	}
	return layout, true
}

// LayoutFromTest returns what a layout-only generated test requires. It reports
// false for any other test, or if a path would leave the test directory.
func LayoutFromTest(source string) (Layout, bool) {
	_, rest, found := strings.Cut(source, "\n"+layoutMarker)
	if !found {
		return Layout{}, false
	}
	line, _, _ := strings.Cut(rest, "\n")
	var layout Layout
	if err := json.Unmarshal([]byte(line), &layout); err != nil {
		return Layout{}, false
	}
	for _, dir := range layout.Dirs {
		if !filepath.IsLocal(dir) {
			return Layout{}, false
		}
	}
	for _, doc := range layout.Docs {
		if !filepath.IsLocal(doc.Path) || !isProseFile(doc.Path) {
			return Layout{}, false
		}
	}
	return layout, true
}
