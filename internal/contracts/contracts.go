package contracts

import (
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"strings"
)

type Task struct {
	TaskID         string   `json:"task_id"`
	Requirements   []string `json:"requirements"`
	SourceRevision string   `json:"source_revision"`
	Attachments    []string `json:"attachments,omitempty"`
}

func (t Task) Validate() error {
	if t.TaskID == "" || len(t.TaskID) > 64 {
		return fmt.Errorf("task_id must contain 1-64 characters")
	}
	for _, r := range t.TaskID {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-' {
			return fmt.Errorf("task_id contains invalid character %q", r)
		}
	}
	if t.SourceRevision == "" {
		return fmt.Errorf("source_revision is required")
	}
	if len(t.Requirements) == 0 {
		return fmt.Errorf("at least one requirement is required")
	}
	return nil
}

type Contract struct {
	SchemaVersion   int              `json:"schema_version"`
	TaskID          string           `json:"task_id"`
	Requirements    []Requirement    `json:"requirements"`
	AcceptanceTests []AcceptanceTest `json:"acceptance_tests"`
	TestFiles       []TestFile       `json:"test_files"`
	Steps           []Step           `json:"steps"`
}

type Requirement struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type AcceptanceTest struct {
	ID             string   `json:"id"`
	CommandID      string   `json:"command_id"`
	RequirementIDs []string `json:"requirement_ids"`
	Step           int      `json:"step"`
	Baseline       string   `json:"baseline"`
}

type TestFile struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	CommandID string `json:"command_id"`
	Step      int    `json:"step"`
}

type Step struct {
	ID            int      `json:"id"`
	Summary       string   `json:"summary"`
	EditablePaths []string `json:"editable_paths"`
	CheckIDs      []string `json:"check_ids"`
}

func (c Contract) Validate(task Task, knownChecks map[string]struct{}) error {
	if c.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schema_version %d", c.SchemaVersion)
	}
	if c.TaskID != task.TaskID {
		return fmt.Errorf("contract task_id %q does not match task %q", c.TaskID, task.TaskID)
	}
	if len(c.Requirements) != len(task.Requirements) {
		return fmt.Errorf("contract requirement count %d differs from task %d", len(c.Requirements), len(task.Requirements))
	}
	for i, requirement := range task.Requirements {
		if c.Requirements[i].Text != requirement {
			return fmt.Errorf("contract requirement %d differs from authoritative task requirement", i+1)
		}
	}
	requirements := make(map[string]struct{}, len(c.Requirements))
	for _, requirement := range c.Requirements {
		if requirement.ID == "" || requirement.Text == "" {
			return fmt.Errorf("requirement id and text are required")
		}
		if _, duplicate := requirements[requirement.ID]; duplicate {
			return fmt.Errorf("duplicate requirement %q", requirement.ID)
		}
		requirements[requirement.ID] = struct{}{}
	}
	if len(c.Steps) == 0 {
		return fmt.Errorf("contract has no steps")
	}
	steps := make(map[int]struct{}, len(c.Steps))
	for i, step := range c.Steps {
		if step.ID != i+1 {
			return fmt.Errorf("step IDs must be contiguous from 1")
		}
		if step.Summary == "" {
			return fmt.Errorf("step %d has no summary", step.ID)
		}
		steps[step.ID] = struct{}{}
		if len(step.EditablePaths) == 0 || len(step.CheckIDs) == 0 {
			return fmt.Errorf("step %d requires editable paths and checks", step.ID)
		}
		for _, p := range step.EditablePaths {
			clean := path.Clean(strings.TrimSpace(p))
			if clean != p || p == "." || strings.HasPrefix(p, "/") ||
				(clean != "workspace" && !strings.HasPrefix(clean, "workspace/")) {
				return fmt.Errorf("step %d contains non-workspace path %q", step.ID, p)
			}
		}
		for _, checkID := range step.CheckIDs {
			if _, ok := knownChecks[checkID]; !ok {
				return fmt.Errorf("step %d uses unknown check %q", step.ID, checkID)
			}
		}
	}
	if len(c.AcceptanceTests) == 0 {
		return fmt.Errorf("contract has no acceptance tests")
	}
	if len(c.TestFiles) == 0 {
		return fmt.Errorf("contract has no frozen acceptance test files")
	}
	testIDs := make(map[string]struct{}, len(c.AcceptanceTests))
	mappedRequirements := make(map[string]struct{})
	for _, test := range c.AcceptanceTests {
		if test.ID == "" {
			return fmt.Errorf("acceptance test id is required")
		}
		if _, duplicate := testIDs[test.ID]; duplicate {
			return fmt.Errorf("duplicate acceptance test %q", test.ID)
		}
		testIDs[test.ID] = struct{}{}
		if _, ok := steps[test.Step]; !ok {
			return fmt.Errorf("test %q refers to missing step %d", test.ID, test.Step)
		}
		if _, ok := knownChecks[test.CommandID]; !ok {
			return fmt.Errorf("test %q uses unknown check %q", test.ID, test.CommandID)
		}
		if len(test.RequirementIDs) == 0 {
			return fmt.Errorf("test %q maps no requirements", test.ID)
		}
		if test.Baseline != "pass" && test.Baseline != "fail" {
			return fmt.Errorf("test %q baseline must be pass or fail", test.ID)
		}
		for _, requirementID := range test.RequirementIDs {
			if _, ok := requirements[requirementID]; !ok {
				return fmt.Errorf("test %q maps unknown requirement %q", test.ID, requirementID)
			}
			mappedRequirements[requirementID] = struct{}{}
		}
	}
	for requirementID := range requirements {
		if _, ok := mappedRequirements[requirementID]; !ok {
			return fmt.Errorf("requirement %q has no acceptance test", requirementID)
		}
	}
	testPaths := make(map[string]bool, len(c.TestFiles))
	for _, file := range c.TestFiles {
		clean := path.Clean(file.Path)
		if clean != file.Path || !strings.HasPrefix(clean, "workspace/") || file.Content == "" {
			return fmt.Errorf("acceptance test file %q must be bounded under workspace and non-empty", file.Path)
		}
		if testPaths[file.Path] {
			return fmt.Errorf("duplicate acceptance test file %q", file.Path)
		}
		testPaths[file.Path] = true
		if _, ok := steps[file.Step]; !ok {
			return fmt.Errorf("test file %q refers to missing step %d", file.Path, file.Step)
		}
		if _, ok := knownChecks[file.CommandID]; !ok {
			return fmt.Errorf("test file %q uses unknown check %q", file.Path, file.CommandID)
		}
		if strings.HasSuffix(clean, ".go") {
			fset := token.NewFileSet()
			if _, err := parser.ParseFile(fset, clean, file.Content, 0); err != nil {
				return fmt.Errorf("test file %q is not valid Go source: %w", file.Path, err)
			}
		}
	}
	return nil
}

type DoerResult struct {
	Status   string   `json:"status"`
	Summary  string   `json:"summary"`
	Edits    []Edit   `json:"edits"`
	CheckIDs []string `json:"check_ids"`
}

type Edit struct {
	BaseRevision string        `json:"base_revision"`
	FilePath     string        `json:"file_path"`
	Replacements []Replacement `json:"replacements"`
}

type Replacement struct {
	Old string `json:"old"`
	New string `json:"new"`
}

func (r DoerResult) Validate() error {
	switch r.Status {
	case "ready_for_verification", "blocked", "contract_issue":
	default:
		return fmt.Errorf("unsupported doer status %q", r.Status)
	}
	if r.Summary == "" {
		return fmt.Errorf("doer summary is required")
	}
	if r.Status == "ready_for_verification" && (len(r.Edits) == 0 || len(r.CheckIDs) == 0) {
		return fmt.Errorf("ready doer result requires edits and checks")
	}
	return nil
}

type Review struct {
	Verdict  string    `json:"verdict"`
	Findings []Finding `json:"findings"`
}

type Finding struct {
	RequirementID string `json:"requirement_id"`
	Severity      string `json:"severity"`
	Summary       string `json:"summary"`
	FilePath      string `json:"file_path,omitempty"`
}

func (r Review) Validate() error {
	switch r.Verdict {
	case "approve", "needs_changes", "contract_issue", "blocked":
	default:
		return fmt.Errorf("unsupported review verdict %q", r.Verdict)
	}
	for _, finding := range r.Findings {
		switch finding.Severity {
		case "error", "warning", "info":
		default:
			return fmt.Errorf("unsupported finding severity %q", finding.Severity)
		}
		if finding.RequirementID == "" || finding.Summary == "" {
			return fmt.Errorf("finding requirement_id and summary are required")
		}
	}
	return nil
}
