package contracts

import (
	"encoding/json"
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

// Normalize canonicalizes authoritative task metadata on a decoded contract and
// repairs double-escaped Go test file sources when unescaping yields valid Go.
func (c *Contract) Normalize(task Task) bool {
	changed := false
	if c.SchemaVersion != 1 {
		c.SchemaVersion = 1
		changed = true
	}
	if task.TaskID != "" && c.TaskID != task.TaskID {
		c.TaskID = task.TaskID
		changed = true
	}
	if len(c.Requirements) == len(task.Requirements) && len(task.Requirements) > 0 {
		seen := make(map[string]bool, len(c.Requirements))
		unique := true
		for _, req := range c.Requirements {
			if req.ID == "" || seen[req.ID] {
				unique = false
				break
			}
			seen[req.ID] = true
		}
		if unique {
			allCanonical := true
			for i := range task.Requirements {
				if !seen[fmt.Sprintf("R%d", i+1)] {
					allCanonical = false
					break
				}
			}
			if allCanonical {
				for i, text := range task.Requirements {
					id := fmt.Sprintf("R%d", i+1)
					if c.Requirements[i].ID != id || c.Requirements[i].Text != text {
						c.Requirements[i] = Requirement{ID: id, Text: text}
						changed = true
					}
				}
			} else {
				for i, text := range task.Requirements {
					if c.Requirements[i].Text != text {
						c.Requirements[i].Text = text
						changed = true
					}
				}
			}
		}
	}
	for i := range c.TestFiles {
		clean := path.Clean(c.TestFiles[i].Path)
		if strings.HasSuffix(clean, ".go") {
			if repaired, ok := RepairDoubleEscapedGo(clean, c.TestFiles[i].Content); ok {
				c.TestFiles[i].Content = repaired
				changed = true
			}
		}
	}
	return changed
}

// Normalize repairs double-escaped whole-file Go creations in a decoded doer result.
func (r *DoerResult) Normalize() bool {
	changed := false
	for i := range r.Edits {
		clean := path.Clean(r.Edits[i].FilePath)
		if !strings.HasSuffix(clean, ".go") || len(r.Edits[i].Replacements) != 1 || r.Edits[i].Replacements[0].Old != "" {
			continue
		}
		if repaired, ok := RepairDoubleEscapedGo(clean, r.Edits[i].Replacements[0].New); ok {
			r.Edits[i].Replacements[0].New = repaired
			changed = true
		}
	}
	return changed
}

// RepairDoubleEscapedGo unescapes Go source code that a model double-escaped
// inside a JSON string (e.g. literal `\n` / `\t` / `\"`). It only returns a
// modified string when the original fails go/parser and the repaired source
// parses cleanly as valid Go.
func RepairDoubleEscapedGo(filename, content string) (string, bool) {
	if isValidGoSource(filename, content) {
		return content, false
	}
	if !strings.Contains(content, `\n`) {
		return content, false
	}
	var unescaped string
	if err := json.Unmarshal([]byte(`"`+strings.TrimSpace(content)+`"`), &unescaped); err == nil {
		if isValidGoSource(filename, unescaped) {
			return unescaped, true
		}
	}
	candidate := unescapeOutsideGoLiterals(content)
	if candidate != content && isValidGoSource(filename, candidate) {
		return candidate, true
	}
	return content, false
}

func isValidGoSource(filename, content string) bool {
	if strings.TrimSpace(content) == "" {
		return false
	}
	fset := token.NewFileSet()
	_, err := parser.ParseFile(fset, filename, content, 0)
	return err == nil
}

func unescapeOutsideGoLiterals(s string) string {
	const (
		stateCode = iota
		stateDoubleQuote
		stateRawQuote
		stateRune
		stateLineComment
		stateBlockComment
	)
	var out strings.Builder
	out.Grow(len(s))
	state := stateCode
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch state {
		case stateCode:
			if c == '\\' && i+1 < len(s) {
				switch s[i+1] {
				case 'n':
					out.WriteByte('\n')
					i++
					continue
				case 'r':
					out.WriteByte('\r')
					i++
					continue
				case 't':
					out.WriteByte('\t')
					i++
					continue
				}
			}
			if c == '/' && i+1 < len(s) {
				if s[i+1] == '/' {
					out.WriteString("//")
					i++
					state = stateLineComment
					continue
				}
				if s[i+1] == '*' {
					out.WriteString("/*")
					i++
					state = stateBlockComment
					continue
				}
			}
			switch c {
			case '"':
				state = stateDoubleQuote
			case '`':
				state = stateRawQuote
			case '\'':
				state = stateRune
			}
			out.WriteByte(c)
		case stateDoubleQuote:
			if c == '\\' && i+1 < len(s) {
				out.WriteByte(c)
				out.WriteByte(s[i+1])
				i++
				continue
			}
			if c == '"' {
				state = stateCode
			}
			out.WriteByte(c)
		case stateRune:
			if c == '\\' && i+1 < len(s) {
				out.WriteByte(c)
				out.WriteByte(s[i+1])
				i++
				continue
			}
			if c == '\'' {
				state = stateCode
			}
			out.WriteByte(c)
		case stateRawQuote:
			if c == '`' {
				state = stateCode
			}
			out.WriteByte(c)
		case stateLineComment:
			if c == '\n' {
				out.WriteByte('\n')
				state = stateCode
				continue
			}
			if c == '\\' && i+1 < len(s) && s[i+1] == 'n' {
				out.WriteByte('\n')
				i++
				state = stateCode
				continue
			}
			out.WriteByte(c)
		case stateBlockComment:
			if c == '*' && i+1 < len(s) && s[i+1] == '/' {
				out.WriteString("*/")
				i++
				state = stateCode
				continue
			}
			if c == '\\' && i+1 < len(s) {
				switch s[i+1] {
				case 'n':
					out.WriteByte('\n')
					i++
					continue
				case 'r':
					out.WriteByte('\r')
					i++
					continue
				case 't':
					out.WriteByte('\t')
					i++
					continue
				}
			}
			out.WriteByte(c)
		}
	}
	return out.String()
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
