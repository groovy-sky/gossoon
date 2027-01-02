package contracts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Draft struct {
	SchemaVersion int         `json:"schema_version"`
	Steps         []DraftStep `json:"steps"`
}

type DraftStep struct {
	Summary        string   `json:"summary"`
	EditablePath   string   `json:"editable_path"`
	PlannedFiles   []string `json:"planned_files,omitempty"`
	RequirementIDs []string `json:"requirement_ids"`
}

type StepTestResult struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Path    string `json:"path"`
}

type WorkResult struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
}

func (d *Draft) Normalize() {
	for i := range d.Steps {
		trimmed := strings.TrimSpace(d.Steps[i].EditablePath)
		for len(trimmed) > 1 && strings.HasSuffix(trimmed, "/") {
			trimmed = strings.TrimSuffix(trimmed, "/")
		}
		if trimmed != "workspace" && strings.HasPrefix(trimmed, "workspace/") {
			base := filepath.Base(trimmed)
			if strings.Contains(base, ".") && !strings.HasPrefix(base, ".") {
				parent := filepath.ToSlash(filepath.Dir(trimmed))
				if parent == "workspace" || strings.HasPrefix(parent, "workspace/") {
					trimmed = parent
				}
			}
		}
		d.Steps[i].EditablePath = trimmed
		if len(d.Steps[i].PlannedFiles) > 0 {
			seen := make(map[string]bool, len(d.Steps[i].PlannedFiles))
			normalized := make([]string, 0, len(d.Steps[i].PlannedFiles))
			for _, pf := range d.Steps[i].PlannedFiles {
				p := filepath.ToSlash(strings.TrimSpace(pf))
				p = strings.TrimPrefix(p, "./")
				if p == "" {
					continue
				}
				if !strings.HasPrefix(p, "workspace/") && trimmed != "" {
					p = strings.TrimSuffix(trimmed, "/") + "/" + strings.TrimPrefix(p, "/")
				}
				p = filepath.ToSlash(filepath.Clean(p))
				if !seen[p] {
					seen[p] = true
					normalized = append(normalized, p)
				}
			}
			d.Steps[i].PlannedFiles = normalized
		}
	}
}

func (d Draft) Validate(task Task, maxSteps int) error {
	if d.SchemaVersion != 1 {
		return fmt.Errorf("unsupported draft schema_version %d", d.SchemaVersion)
	}
	if len(d.Steps) == 0 {
		return fmt.Errorf("draft has no steps")
	}
	if maxSteps > 0 && len(d.Steps) > maxSteps {
		return fmt.Errorf("draft has %d steps; maximum is %d", len(d.Steps), maxSteps)
	}
	knownRequirements := make(map[string]bool, len(task.Requirements))
	for i := range task.Requirements {
		knownRequirements[fmt.Sprintf("R%d", i+1)] = true
	}
	covered := make(map[string]bool, len(task.Requirements))
	for i, step := range d.Steps {
		if strings.TrimSpace(step.Summary) == "" {
			return fmt.Errorf("draft step %d has no summary", i+1)
		}
		clean := filepath.ToSlash(filepath.Clean(step.EditablePath))
		if clean != step.EditablePath || (clean != "workspace" && !strings.HasPrefix(clean, "workspace/")) {
			return fmt.Errorf("draft step %d has non-workspace editable path %q", i+1, step.EditablePath)
		}
		for _, pf := range step.PlannedFiles {
			if err := validatePlannedFilePath(pf, []string{step.EditablePath}); err != nil {
				return fmt.Errorf("draft step %d planned file %q: %w", i+1, pf, err)
			}
		}
		if len(step.RequirementIDs) == 0 {
			return fmt.Errorf("draft step %d maps no requirements", i+1)
		}
		seen := map[string]bool{}
		for _, id := range step.RequirementIDs {
			if !knownRequirements[id] {
				return fmt.Errorf("draft step %d maps unknown requirement %q", i+1, id)
			}
			if seen[id] {
				return fmt.Errorf("draft step %d maps requirement %q more than once", i+1, id)
			}
			seen[id] = true
			covered[id] = true
		}
	}
	var missing []string
	for i := range task.Requirements {
		id := fmt.Sprintf("R%d", i+1)
		if !covered[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("draft is missing requirement_ids %s; include every requirement ID in at least one step's requirement_ids array",
			strings.Join(missing, ", "))
	}
	return nil
}

func BuildContract(task Task, draft Draft, results []StepTestResult, workspaceRoot string, checks []string) (Contract, error) {
	if err := draft.Validate(task, 0); err != nil {
		return Contract{}, err
	}
	if len(results) != len(draft.Steps) {
		return Contract{}, fmt.Errorf("received %d test results for %d draft steps", len(results), len(draft.Steps))
	}
	contract := Contract{
		SchemaVersion:   2,
		TaskID:          task.TaskID,
		Requirements:    make([]Requirement, len(task.Requirements)),
		AcceptanceTests: make([]AcceptanceTest, len(draft.Steps)),
		TestFiles:       make([]TestFile, len(draft.Steps)),
		Steps:           make([]Step, len(draft.Steps)),
	}
	for i, text := range task.Requirements {
		contract.Requirements[i] = Requirement{ID: fmt.Sprintf("R%d", i+1), Text: text}
	}
	seenPaths := map[string]bool{}
	for i, draftStep := range draft.Steps {
		step := i + 1
		result := results[i]
		if result.Status != "ready" {
			return Contract{}, fmt.Errorf("step %d test result status is %q", step, result.Status)
		}
		if strings.TrimSpace(result.Summary) == "" {
			return Contract{}, fmt.Errorf("step %d test result has no summary", step)
		}
		testPath := filepath.ToSlash(filepath.Clean(result.Path))
		if testPath != result.Path || !strings.HasPrefix(testPath, "workspace/") ||
			!strings.HasSuffix(testPath, "_test.go") {
			return Contract{}, fmt.Errorf("step %d test path %q is not a workspace Go test path", step, result.Path)
		}
		if draftStep.EditablePath != "workspace" &&
			!strings.HasPrefix(testPath, strings.TrimSuffix(draftStep.EditablePath, "/")+"/") {
			return Contract{}, fmt.Errorf("step %d test path %q is outside editable path %q", step, testPath, draftStep.EditablePath)
		}
		if seenPaths[testPath] {
			return Contract{}, fmt.Errorf("test path %q is used by more than one step", testPath)
		}
		seenPaths[testPath] = true
		relative := strings.TrimPrefix(testPath, "workspace/")
		content, err := os.ReadFile(filepath.Join(workspaceRoot, filepath.FromSlash(relative)))
		if err != nil {
			return Contract{}, fmt.Errorf("read step %d test %s: %w", step, testPath, err)
		}
		if len(content) == 0 {
			return Contract{}, fmt.Errorf("step %d test %s is empty", step, testPath)
		}
		if err := ValidateGoTest(testPath, string(content)); err != nil {
			return Contract{}, fmt.Errorf("step %d test %s: %w", step, testPath, err)
		}
		contract.Steps[i] = Step{
			ID:            step,
			Summary:       draftStep.Summary,
			EditablePaths: []string{draftStep.EditablePath},
			PlannedFiles:  append([]string(nil), draftStep.PlannedFiles...),
			CheckIDs:      append([]string(nil), checks...),
		}
		contract.AcceptanceTests[i] = AcceptanceTest{
			ID:             fmt.Sprintf("T%d", step),
			CommandID:      "go-test",
			RequirementIDs: append([]string(nil), draftStep.RequirementIDs...),
			Step:           step,
		}
		contract.TestFiles[i] = TestFile{
			Path:      testPath,
			Content:   string(content),
			CommandID: "go-test",
			Step:      step,
		}
	}
	return contract, nil
}

func ValidateDraftContract(draft Draft, contract Contract) error {
	if len(draft.Steps) != len(contract.Steps) ||
		len(draft.Steps) != len(contract.AcceptanceTests) ||
		len(draft.Steps) != len(contract.TestFiles) {
		return fmt.Errorf("contract cardinality does not match draft")
	}
	for i, draftStep := range draft.Steps {
		step := contract.Steps[i]
		test := contract.AcceptanceTests[i]
		file := contract.TestFiles[i]
		number := i + 1
		if step.ID != number || step.Summary != draftStep.Summary ||
			len(step.EditablePaths) != 1 || step.EditablePaths[0] != draftStep.EditablePath {
			return fmt.Errorf("contract step %d does not match draft", number)
		}
		if test.ID != fmt.Sprintf("T%d", number) || test.Step != number ||
			!sameStrings(test.RequirementIDs, draftStep.RequirementIDs) {
			return fmt.Errorf("acceptance test %d does not match draft", number)
		}
		if file.Step != number || test.CommandID != "go-test" || file.CommandID != "go-test" {
			return fmt.Errorf("test file %d does not match acceptance command", number)
		}
	}
	return nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
