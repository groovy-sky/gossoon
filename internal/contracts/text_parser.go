package contracts

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	thinkBlockPattern = regexp.MustCompile(`(?s)<think>.*?</think>`)
	stepHeaderPattern = regexp.MustCompile(`(?i)^#{1,6}\s*step(?:\s+(\d+))?\s*:?\s*(.*)$`)
	testHeaderPattern = regexp.MustCompile(`(?i)^#{1,6}\s*(?:acceptance[_\s-]+)?test(?:\s+([A-Za-z0-9._-]+))?\s*:?\s*$`)
	fileHeaderPattern = regexp.MustCompile(`(?i)^#{1,6}\s*(?:test[_\s-]+)?file(?:\s+(.+))?\s*$`)
	testIDPattern     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)
	reqIDTokenPattern = regexp.MustCompile(`\bR[0-9]+\b`)
)

// ParseContractText parses a planner's plain-text contract response into a
// Contract, filling authoritative task metadata (schema_version, task_id,
// requirements) from task and canonicalizing step/test IDs. If raw is a JSON
// object, it falls back to JSON decoding for backwards compatibility.
func ParseContractText(raw string, task Task) (Contract, error) {
	cleaned := stripThinkingBlocks(raw)
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return Contract{}, fmt.Errorf("empty contract response")
	}

	if strings.HasPrefix(trimmed, "{") {
		var c Contract
		if err := json.Unmarshal([]byte(trimmed), &c); err == nil {
			applyAuthoritativeTask(&c, task)
			canonicalizeTestIDs(&c)
			return c, nil
		}
	}

	var contract Contract
	applyAuthoritativeTask(&contract, task)

	type sectionKind int
	const (
		sectionNone sectionKind = iota
		sectionStep
		sectionTest
		sectionFile
	)

	var (
		currentKind sectionKind
		curStep     Step
		curTest     AcceptanceTest
		curFile     TestFile
		inFence     bool
		fenceMarker string
		codeLines   []string
		rawFileBody []string
	)

	flush := func() {
		switch currentKind {
		case sectionStep:
			if curStep.ID == 0 {
				curStep.ID = len(contract.Steps) + 1
			}
			contract.Steps = append(contract.Steps, curStep)
			curStep = Step{}
		case sectionTest:
			contract.AcceptanceTests = append(contract.AcceptanceTests, curTest)
			curTest = AcceptanceTest{}
		case sectionFile:
			if len(codeLines) > 0 {
				curFile.Content = strings.TrimRight(strings.Join(codeLines, "\n"), "\n") + "\n"
			} else if len(rawFileBody) > 0 {
				curFile.Content = strings.TrimSpace(strings.Join(rawFileBody, "\n")) + "\n"
			}
			if curFile.CommandID == "" && strings.HasSuffix(curFile.Path, ".go") {
				curFile.CommandID = "go-test"
			}
			contract.TestFiles = append(contract.TestFiles, curFile)
			curFile = TestFile{}
			codeLines = nil
			rawFileBody = nil
		}
		currentKind = sectionNone
		inFence = false
		fenceMarker = ""
	}

	lines := strings.Split(cleaned, "\n")
	for _, line := range lines {
		trimmedLine := strings.TrimSpace(line)

		if currentKind == sectionFile && inFence {
			if isClosingFence(trimmedLine, fenceMarker) {
				inFence = false
				fenceMarker = ""
				continue
			}
			codeLines = append(codeLines, line)
			continue
		}

		if currentKind == sectionFile && len(codeLines) == 0 && strings.HasPrefix(trimmedLine, "```") {
			inFence = true
			fenceMarker = leadingBackticks(trimmedLine)
			continue
		}

		if m := stepHeaderPattern.FindStringSubmatch(trimmedLine); m != nil {
			flush()
			currentKind = sectionStep
			if m[1] != "" {
				if id, err := strconv.Atoi(m[1]); err == nil && id > 0 {
					curStep.ID = id
				}
			}
			if extra := strings.TrimSpace(m[2]); extra != "" {
				curStep.Summary = extra
			}
			continue
		}
		if m := testHeaderPattern.FindStringSubmatch(trimmedLine); m != nil {
			flush()
			currentKind = sectionTest
			curTest.ID = strings.TrimSpace(m[1])
			continue
		}
		if m := fileHeaderPattern.FindStringSubmatch(trimmedLine); m != nil {
			flush()
			currentKind = sectionFile
			curFile.Path = cleanScalar(m[1])
			continue
		}

		if currentKind == sectionNone || trimmedLine == "" {
			if currentKind == sectionFile && len(rawFileBody) > 0 {
				rawFileBody = append(rawFileBody, line)
			}
			continue
		}

		key, val, hasKV := splitKeyValue(trimmedLine)
		switch currentKind {
		case sectionStep:
			if !hasKV {
				continue
			}
			switch key {
			case "id", "step":
				if id, err := strconv.Atoi(cleanScalar(val)); err == nil && id > 0 {
					curStep.ID = id
				}
			case "summary", "description":
				curStep.Summary = cleanScalar(val)
			case "editable_paths", "editable_path", "paths":
				curStep.EditablePaths = append(curStep.EditablePaths, parseList(val)...)
			case "check_ids", "checks", "check_id":
				curStep.CheckIDs = append(curStep.CheckIDs, parseList(val)...)
			}
		case sectionTest:
			if !hasKV {
				continue
			}
			switch key {
			case "id", "test_id":
				curTest.ID = cleanScalar(val)
			case "step":
				if id, err := strconv.Atoi(cleanScalar(val)); err == nil && id > 0 {
					curTest.Step = id
				}
			case "command_id", "command", "check_id":
				curTest.CommandID = cleanScalar(val)
			case "baseline":
				curTest.Baseline = strings.ToLower(cleanScalar(val))
			case "requirements", "requirement_ids", "requirement_id":
				curTest.RequirementIDs = append(curTest.RequirementIDs, parseRequirementIDs(val)...)
			}
		case sectionFile:
			if hasKV && len(codeLines) == 0 && len(rawFileBody) == 0 {
				switch key {
				case "path", "file", "file_path":
					curFile.Path = cleanScalar(val)
					continue
				case "step":
					if id, err := strconv.Atoi(cleanScalar(val)); err == nil && id > 0 {
						curFile.Step = id
					}
					continue
				case "command_id", "command", "check_id":
					curFile.CommandID = cleanScalar(val)
					continue
				}
			}
			if len(codeLines) == 0 {
				rawFileBody = append(rawFileBody, line)
			}
		}
	}
	flush()

	if len(contract.Steps) == 0 && len(contract.AcceptanceTests) == 0 && len(contract.TestFiles) == 0 {
		return Contract{}, fmt.Errorf("no STEP, TEST, or FILE sections found in planner output")
	}

	// Default step=1 when only a single step exists and a test/file omitted it.
	if len(contract.Steps) == 1 {
		for i := range contract.AcceptanceTests {
			if contract.AcceptanceTests[i].Step == 0 {
				contract.AcceptanceTests[i].Step = contract.Steps[0].ID
			}
		}
		for i := range contract.TestFiles {
			if contract.TestFiles[i].Step == 0 {
				contract.TestFiles[i].Step = contract.Steps[0].ID
			}
		}
	}

	canonicalizeTestIDs(&contract)
	return contract, nil
}

func applyAuthoritativeTask(c *Contract, task Task) {
	c.SchemaVersion = 1
	if task.TaskID != "" {
		c.TaskID = task.TaskID
	}
	if len(task.Requirements) > 0 {
		reqs := make([]Requirement, len(task.Requirements))
		for i, text := range task.Requirements {
			reqs[i] = Requirement{
				ID:   fmt.Sprintf("R%d", i+1),
				Text: text,
			}
		}
		c.Requirements = reqs
	}
}

func canonicalizeTestIDs(c *Contract) {
	used := make(map[string]bool, len(c.AcceptanceTests))
	nextNum := 1
	nextID := func() string {
		for {
			candidate := fmt.Sprintf("T%d", nextNum)
			nextNum++
			if !used[candidate] {
				return candidate
			}
		}
	}
	for i := range c.AcceptanceTests {
		id := strings.TrimSpace(c.AcceptanceTests[i].ID)
		if !testIDPattern.MatchString(id) || used[id] {
			id = nextID()
		}
		c.AcceptanceTests[i].ID = id
		used[id] = true
	}
}

func stripThinkingBlocks(s string) string {
	s = thinkBlockPattern.ReplaceAllString(s, "")
	if idx := strings.LastIndex(s, "</think>"); idx >= 0 {
		s = s[idx+len("</think>"):]
	}
	return s
}

func splitKeyValue(line string) (string, string, bool) {
	line = strings.TrimLeft(line, "-* ")
	colon := strings.IndexByte(line, ':')
	if colon <= 0 {
		return "", "", false
	}
	rawKey := strings.TrimSpace(line[:colon])
	rawKey = strings.Trim(rawKey, "`*_")
	key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(rawKey, " ", "_"), "-", "_"))
	if key == "" {
		return "", "", false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '_' {
			return "", "", false
		}
	}
	return key, strings.TrimSpace(line[colon+1:]), true
}

func cleanScalar(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "`\"'")
	return strings.TrimSpace(s)
}

func parseList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := cleanScalar(part); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func parseRequirementIDs(s string) []string {
	matches := reqIDTokenPattern.FindAllString(s, -1)
	if len(matches) == 0 {
		return parseList(s)
	}
	seen := make(map[string]bool, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

func leadingBackticks(line string) string {
	count := 0
	for count < len(line) && line[count] == '`' {
		count++
	}
	return strings.Repeat("`", count)
}

func isClosingFence(line, marker string) bool {
	if marker == "" || !strings.HasPrefix(line, marker) {
		return false
	}
	return strings.TrimSpace(strings.TrimLeft(line, "`")) == ""
}
