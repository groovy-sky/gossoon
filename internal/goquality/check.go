package goquality

import (
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
)

// CheckReport summarizes static code-quality findings for a single Go file.
type CheckReport struct {
	Path     string   `json:"path"`
	Clean    bool     `json:"clean"`
	Issues   []string `json:"issues,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// CheckSource runs pure-Go static diagnostics on Go source without executing it.
// Issues are compile/policy blockers (syntax, third-party imports, missing or
// unused imports, unused local variables); Warnings are maintainability hints
// (formatting drift, oversized or high-complexity functions).
func CheckSource(filename, content string) CheckReport {
	report := CheckReport{Path: filename, Clean: true}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filename, content, parser.ParseComments)
	if err != nil {
		report.Clean = false
		report.Issues = append(report.Issues, fmt.Sprintf("syntax error: %v", err))
		return report
	}

	for _, spec := range parsed.Imports {
		importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			report.Issues = append(report.Issues, fmt.Sprintf("invalid import path %s", spec.Path.Value))
			continue
		}
		if isThirdPartyImport(importPath) {
			report.Issues = append(report.Issues, fmt.Sprintf("third-party import %q is not allowed; use only Go stdlib", importPath))
		}
	}

	if analysis, err := analyzeImports(parsed); err == nil {
		if len(analysis.missing) > 0 {
			names := make([]string, 0, len(analysis.missing))
			for name := range analysis.missing {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				report.Issues = append(report.Issues, fmt.Sprintf("missing import %q for %s", analysis.missing[name], name))
			}
		}
		var unusedImports []string
		for name, importPath := range analysis.imported {
			if !analysis.used[name] {
				unusedImports = append(unusedImports, importPath)
			}
		}
		sort.Strings(unusedImports)
		for _, imp := range unusedImports {
			report.Issues = append(report.Issues, fmt.Sprintf("unused import %q", imp))
		}
	}

	for _, u := range FindUnusedVars(fset, parsed) {
		report.Issues = append(report.Issues, fmt.Sprintf("line %d: declared and not used: %q", u.Line, u.Name))
	}

	if formatted, fmtErr := format.Source([]byte(content)); fmtErr == nil && string(formatted) != content {
		report.Warnings = append(report.Warnings, "file is not gofmt-formatted (run coreutils_go_cleanup)")
	}

	if outline, outErr := OutlineFile(filename, content); outErr == nil {
		for _, fn := range outline.Functions {
			if fn.Oversized {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"line %d: function %s is oversized (%d lines, complexity=%d); split into smaller helper functions",
					fn.StartLine, fn.Name, fn.Lines, fn.Complexity))
			}
		}
	}

	report.Clean = len(report.Issues) == 0
	return report
}
