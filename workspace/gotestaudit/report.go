package gotestaudit

import (
	"encoding/json"
	"fmt"
)

type ReportConfig struct {
	MinTests        int
	RequireExported bool
	JSONOutput      bool
}

type Report struct {
	Passed           bool
	Errors           []string
	Findings         []TestFinding
	UnreferencedSyms []string
}

func GenerateReport(res *AuditResult, config ReportConfig) (*Report, error) {
	report := &Report{
		Passed:           true,
		Findings:         res.Tests,
		UnreferencedSyms: res.Unreferenced,
	}

	if len(report.Findings) < config.MinTests {
		report.Passed = false
		report.Errors = append(report.Errors, fmt.Sprintf("minimum test count not met: expected %d, got %d", config.MinTests, len(report.Findings)))
	}

	if config.RequireExported && len(res.TestedSymbols) == 0 {
		// This is a placeholder for logic in step 2/3
	}

	return report, nil
}

func (r *Report) ToJSON() ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

func (r *Report) ToText() string {
	text := "Audit Report\n"
	text += fmt.Sprintf("Status: %v\n", r.Passed)
	if len(r.Errors) > 0 {
		text += "Errors:\n"
		for _, err := range r.Errors {
			text += fmt.Sprintf("- %s\n", err)
		}
	}
	text += "\nFindings:\n"
	for _, f := range r.Findings {
		text += fmt.Sprintf("[%s] %s:%d - %s\n", f.Type, f.FileName, f.Line, f.Name)
	}
	text += "\nUnreferenced Symbols:\n"
	for _, s := range r.UnreferencedSyms {
		text += fmt.Sprintf("- %s\n", s)
	}
	return text
}
