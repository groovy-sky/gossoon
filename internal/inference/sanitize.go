package inference

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/state"
)

type plannerReviseInput struct {
	Task             *contracts.Task     `json:"task"`
	PreviousContract *contracts.Contract `json:"previous_contract"`
	ReviewFeedback   *contracts.Review   `json:"review_feedback"`
}

type reviewBundleInput struct {
	State         *state.State        `json:"state"`
	Task          *contracts.Task     `json:"task"`
	Contract      *contracts.Contract `json:"contract"`
	Step          int                 `json:"step"`
	CandidateDiff string              `json:"candidate_diff"`
}

type doerBundleInput struct {
	State          *state.State        `json:"state"`
	Task           *contracts.Task     `json:"task"`
	Contract       *contracts.Contract `json:"contract"`
	AssignedStep   int                 `json:"assigned_step"`
	WorkspaceFiles []string            `json:"workspace_files"`
}

var filteredGenericKeys = map[string]bool{
	"schema_version":    true,
	"source_revision":   true,
	"job_guid":          true,
	"state_branch":      true,
	"candidate_branch":  true,
	"contract_sha256":   true,
	"acceptance_sha256": true,
	"prompt_revision":   true,
	"profile_revision":  true,
	"policy_revision":   true,
	"runtime_digest":    true,
	"model_digest":      true,
	"provenance":        true,
	"pending_dispatch":  true,
	"history":           true,
}

// SanitizePromptInput parses a JSON inference input payload, strips internal
// controller metadata and unsafe control characters, unescapes embedded code,
// and returns normalized plain text suitable for querying an LLM.
func SanitizePromptInput(kind string, raw []byte, authoritativeTask *contracts.Task) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		if authoritativeTask != nil && authoritativeTask.TaskID != "" {
			var b strings.Builder
			writeTaskSection(&b, *authoritativeTask)
			return strings.TrimSpace(b.String())
		}
		return ""
	}
	if !json.Valid(trimmed) {
		return sanitizeMultiline(string(trimmed))
	}

	switch kind {
	case "contract":
		if text, ok := formatContractInput(trimmed, authoritativeTask); ok {
			return text
		}
	case "review":
		if text, ok := formatReviewInput(trimmed); ok {
			return text
		}
	case "doer-result":
		if text, ok := formatDoerInput(trimmed); ok {
			return text
		}
	}

	return formatGenericJSON(trimmed)
}

func formatContractInput(raw []byte, authoritativeTask *contracts.Task) (string, bool) {
	var revise plannerReviseInput
	if err := json.Unmarshal(raw, &revise); err == nil &&
		(revise.Task != nil || revise.PreviousContract != nil || revise.ReviewFeedback != nil) {
		var b strings.Builder
		task := authoritativeTask
		if task == nil {
			task = revise.Task
		}
		if task != nil && (task.TaskID != "" || len(task.Requirements) > 0) {
			writeTaskSection(&b, *task)
		}
		if revise.ReviewFeedback != nil {
			writeReviewSection(&b, "Review Feedback", *revise.ReviewFeedback)
		}
		if revise.PreviousContract != nil {
			writeContractSection(&b, "Previous Contract", *revise.PreviousContract)
		}
		if out := strings.TrimSpace(b.String()); out != "" {
			return out, true
		}
	}

	var task contracts.Task
	if err := json.Unmarshal(raw, &task); err == nil && (task.TaskID != "" || len(task.Requirements) > 0) {
		if authoritativeTask != nil && authoritativeTask.TaskID != "" {
			task = *authoritativeTask
		}
		var b strings.Builder
		writeTaskSection(&b, task)
		return strings.TrimSpace(b.String()), true
	}

	return "", false
}

func formatReviewInput(raw []byte) (string, bool) {
	var bundle reviewBundleInput
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return "", false
	}
	if bundle.Task == nil && bundle.Contract == nil && bundle.State == nil && bundle.CandidateDiff == "" && bundle.Step == 0 {
		return "", false
	}

	var b strings.Builder
	if bundle.Task != nil {
		writeTaskSection(&b, *bundle.Task)
	}
	if bundle.State != nil || bundle.Step > 0 {
		writeSectionHeader(&b, "Review Target")
		step := bundle.Step
		if step == 0 && bundle.State != nil {
			step = bundle.State.Step
		}
		if step > 0 {
			if bundle.State != nil && bundle.State.TotalSteps > 0 {
				fmt.Fprintf(&b, "step: %d of %d\n", step, bundle.State.TotalSteps)
			} else {
				fmt.Fprintf(&b, "step: %d\n", step)
			}
		}
		if bundle.State != nil {
			if bundle.State.Phase != "" {
				fmt.Fprintf(&b, "phase: %s\n", sanitizeInline(string(bundle.State.Phase)))
			}
			if bundle.State.AttemptCount > 0 {
				fmt.Fprintf(&b, "attempt: %d\n", bundle.State.AttemptCount)
			}
			if bundle.State.CycleCount > 0 {
				fmt.Fprintf(&b, "cycle: %d\n", bundle.State.CycleCount)
			}
		}
	}
	if bundle.Contract != nil {
		title := "Proposed Contract"
		if bundle.CandidateDiff != "" || bundle.Step > 0 {
			title = "Approved Contract"
		}
		writeContractSection(&b, title, *bundle.Contract)
	}
	if diff := sanitizeMultiline(bundle.CandidateDiff); diff != "" {
		writeSectionHeader(&b, "Candidate Diff")
		writeCodeFence(&b, "diff", diff)
	}
	return strings.TrimSpace(b.String()), true
}

func formatDoerInput(raw []byte) (string, bool) {
	var bundle doerBundleInput
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return "", false
	}
	if bundle.Task == nil && bundle.Contract == nil && bundle.State == nil && bundle.AssignedStep == 0 && len(bundle.WorkspaceFiles) == 0 {
		return "", false
	}

	var b strings.Builder
	stepNum := bundle.AssignedStep
	if stepNum == 0 && bundle.State != nil {
		stepNum = bundle.State.Step
	}
	if stepNum > 0 || (bundle.State != nil && bundle.State.CandidateRevision != "") {
		writeSectionHeader(&b, "Assignment")
		if stepNum > 0 {
			fmt.Fprintf(&b, "assigned_step: %d\n", stepNum)
		}
		if bundle.State != nil && bundle.State.CandidateRevision != "" {
			fmt.Fprintf(&b, "candidate_revision: %s\n", sanitizeInline(bundle.State.CandidateRevision))
		}
		if bundle.Contract != nil && stepNum > 0 {
			for _, step := range bundle.Contract.Steps {
				if step.ID == stepNum {
					fmt.Fprintf(&b, "summary: %s\n", sanitizeInline(step.Summary))
					if len(step.EditablePaths) > 0 {
						fmt.Fprintf(&b, "editable_paths: %s\n", strings.Join(sanitizeSlice(step.EditablePaths), ", "))
					}
					if len(step.CheckIDs) > 0 {
						fmt.Fprintf(&b, "check_ids: %s\n", strings.Join(sanitizeSlice(step.CheckIDs), ", "))
					}
					break
				}
			}
		}
	}
	if bundle.Task != nil {
		writeTaskSection(&b, *bundle.Task)
	}
	if bundle.Contract != nil {
		writeContractSection(&b, "Approved Contract", *bundle.Contract)
	}
	if len(bundle.WorkspaceFiles) > 0 {
		writeSectionHeader(&b, "Workspace Files")
		for _, file := range sanitizeSlice(bundle.WorkspaceFiles) {
			fmt.Fprintf(&b, "- %s\n", file)
		}
	}
	return strings.TrimSpace(b.String()), true
}

func writeTaskSection(b *strings.Builder, task contracts.Task) {
	writeSectionHeader(b, "Task")
	if id := sanitizeInline(task.TaskID); id != "" {
		fmt.Fprintf(b, "task_id: %s\n", id)
	}
	if len(task.Requirements) > 0 {
		fmt.Fprintf(b, "requirement_count: %d\n\n## Requirements\n", len(task.Requirements))
		for i, req := range task.Requirements {
			fmt.Fprintf(b, "- R%d: %s\n", i+1, sanitizeInline(req))
		}
	}
	if len(task.Attachments) > 0 {
		b.WriteString("\n## Attachments\n")
		for _, attachment := range sanitizeSlice(task.Attachments) {
			fmt.Fprintf(b, "- %s\n", attachment)
		}
	}
}

func writeReviewSection(b *strings.Builder, title string, review contracts.Review) {
	writeSectionHeader(b, title)
	if verdict := sanitizeInline(review.Verdict); verdict != "" {
		fmt.Fprintf(b, "verdict: %s\n", verdict)
	}
	if len(review.Findings) > 0 {
		b.WriteString("\n## Findings\n")
		for _, f := range review.Findings {
			loc := ""
			if fp := sanitizeInline(f.FilePath); fp != "" {
				loc = fmt.Sprintf(" (%s)", fp)
			}
			fmt.Fprintf(b, "- [%s] %s%s: %s\n",
				sanitizeInline(f.Severity),
				sanitizeInline(f.RequirementID),
				loc,
				sanitizeInline(f.Summary),
			)
		}
	}
}

func writeContractSection(b *strings.Builder, title string, contract contracts.Contract) {
	writeSectionHeader(b, title)
	if len(contract.Steps) > 0 {
		b.WriteString("## Steps\n")
		for _, step := range contract.Steps {
			fmt.Fprintf(b, "- Step %d: %s\n", step.ID, sanitizeInline(step.Summary))
			if len(step.EditablePaths) > 0 {
				fmt.Fprintf(b, "  editable_paths: %s\n", strings.Join(sanitizeSlice(step.EditablePaths), ", "))
			}
			if len(step.CheckIDs) > 0 {
				fmt.Fprintf(b, "  check_ids: %s\n", strings.Join(sanitizeSlice(step.CheckIDs), ", "))
			}
		}
	}
	if len(contract.AcceptanceTests) > 0 {
		if len(contract.Steps) > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## Acceptance Tests\n")
		for _, test := range contract.AcceptanceTests {
			fmt.Fprintf(b, "- %s: step=%d, command_id=%s, baseline=%s, requirements=%s\n",
				sanitizeInline(test.ID),
				test.Step,
				sanitizeInline(test.CommandID),
				sanitizeInline(test.Baseline),
				strings.Join(sanitizeSlice(test.RequirementIDs), ", "),
			)
		}
	}
	if len(contract.TestFiles) > 0 {
		b.WriteString("\n## Test Files\n")
		for _, tf := range contract.TestFiles {
			cleanPath := sanitizeInline(tf.Path)
			content := tf.Content
			if strings.HasSuffix(path.Clean(cleanPath), ".go") {
				if repaired, ok := contracts.RepairDoubleEscapedGo(cleanPath, content); ok {
					content = repaired
				}
			}
			content = sanitizeMultiline(content)
			fmt.Fprintf(b, "### %s (step=%d, command_id=%s)\n", cleanPath, tf.Step, sanitizeInline(tf.CommandID))
			lang := ""
			if strings.HasSuffix(cleanPath, ".go") {
				lang = "go"
			}
			writeCodeFence(b, lang, content)
		}
	}
}

func formatGenericJSON(raw []byte) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return sanitizeMultiline(string(raw))
	}
	var b strings.Builder
	writeGenericValue(&b, value, 0)
	return strings.TrimSpace(b.String())
}

func writeGenericValue(b *strings.Builder, value any, indent int) {
	prefix := strings.Repeat("  ", indent)
	switch typed := value.(type) {
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for k := range typed {
			if filteredGenericKeys[k] {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := typed[k]
			switch child := v.(type) {
			case map[string]any, []any:
				fmt.Fprintf(b, "%s%s:\n", prefix, sanitizeInline(k))
				writeGenericValue(b, child, indent+1)
			case string:
				clean := sanitizeMultiline(child)
				if strings.Contains(clean, "\n") {
					fmt.Fprintf(b, "%s%s:\n", prefix, sanitizeInline(k))
					writeCodeFence(b, "", clean)
				} else {
					fmt.Fprintf(b, "%s%s: %s\n", prefix, sanitizeInline(k), clean)
				}
			default:
				fmt.Fprintf(b, "%s%s: %v\n", prefix, sanitizeInline(k), v)
			}
		}
	case []any:
		for _, item := range typed {
			switch child := item.(type) {
			case map[string]any, []any:
				fmt.Fprintf(b, "%s-\n", prefix)
				writeGenericValue(b, child, indent+1)
			case string:
				fmt.Fprintf(b, "%s- %s\n", prefix, sanitizeInline(child))
			default:
				fmt.Fprintf(b, "%s- %v\n", prefix, item)
			}
		}
	case string:
		fmt.Fprintf(b, "%s%s\n", prefix, sanitizeMultiline(typed))
	default:
		fmt.Fprintf(b, "%s%v\n", prefix, typed)
	}
}

func writeSectionHeader(b *strings.Builder, title string) {
	if b.Len() > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "# %s\n", title)
}

func writeCodeFence(b *strings.Builder, lang, content string) {
	fence := "```"
	for strings.Contains(content, fence) {
		fence += "`"
	}
	fmt.Fprintf(b, "%s%s\n%s\n%s\n", fence, lang, content, fence)
}

func sanitizeSlice(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if cleaned := sanitizeInline(item); cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func sanitizeInline(s string) string {
	cleaned := stripUnsafeRunes(s, false)
	return strings.Join(strings.Fields(cleaned), " ")
}

func sanitizeMultiline(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	cleaned := stripUnsafeRunes(s, true)
	lines := strings.Split(cleaned, "\n")
	out := make([]string, 0, len(lines))
	blankRun := 0
	for _, line := range lines {
		trimmed := strings.TrimRightFunc(line, unicode.IsSpace)
		if trimmed == "" {
			blankRun++
			if blankRun <= 2 {
				out = append(out, "")
			}
			continue
		}
		blankRun = 0
		out = append(out, trimmed)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func stripUnsafeRunes(s string, keepNewlines bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' {
			if keepNewlines {
				b.WriteRune('\n')
			} else {
				b.WriteRune(' ')
			}
			continue
		}
		if r == '\t' {
			if keepNewlines {
				b.WriteRune('\t')
			} else {
				b.WriteRune(' ')
			}
			continue
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
