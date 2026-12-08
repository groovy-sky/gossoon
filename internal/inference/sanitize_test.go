package inference

import (
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/contracts"
)

func TestSanitizePromptInputContractTaskFiltersMetadataAndControlChars(t *testing.T) {
	raw := []byte(`{
  "task_id": "issue-2",
  "requirements": [
    "Implement\u202e a terminal-based\u0000 Tetris game.",
    "Support\tkeyboard   controls."
  ],
  "source_revision": "f34ec271d0bc41527c6d36ef4f34b88b105ee556"
}`)
	auth := &contracts.Task{
		TaskID:         "issue-2",
		Requirements:   []string{"Implement\u202e a terminal-based\x00 Tetris game.", "Support\tkeyboard   controls."},
		SourceRevision: "f34ec271d0bc41527c6d36ef4f34b88b105ee556",
	}
	got := SanitizePromptInput("contract", raw, auth)
	if strings.Contains(got, "source_revision") || strings.Contains(got, "f34ec271d0bc41527c6d36ef4f34b88b105ee556") {
		t.Fatalf("expected source_revision to be filtered out, got:\n%s", got)
	}
	if strings.Contains(got, "\u202e") || strings.Contains(got, "\x00") {
		t.Fatalf("expected control/bidi runes to be stripped, got:\n%s", got)
	}
	for _, want := range []string{
		"task_id: issue-2",
		"- R1: Implement a terminal-based Tetris game.",
		"- R2: Support keyboard controls.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestSanitizePromptInputDoerFiltersStateNoise(t *testing.T) {
	raw := []byte(`{
  "state": {
    "schema_version": 3,
    "task_id": "issue-2",
    "job_guid": "f9396a44-c315-5b11-aacb-ed4cffeb81bd",
    "phase": "IMPLEMENTING",
    "step": 1,
    "total_steps": 2,
    "candidate_revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    "runtime_digest": "sha256:secretnoise",
    "history": [{"timestamp":"2026-01-01T00:00:00Z","from":"SPECIFYING","to":"IMPLEMENTING","event":"approve","revision":1}]
  },
  "task": {
    "task_id": "issue-2",
    "requirements": ["Return a greeting."],
    "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  },
  "contract": {
    "schema_version": 2,
    "task_id": "issue-2",
    "requirements": [{"id": "R1", "text": "Return a greeting."}],
    "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1}],
    "test_files": [{"path": "workspace/greeter/greeter_test.go", "content": "package greeter\n", "command_id": "go-test", "step": 1}],
    "steps": [{"id": 1, "summary": "Write greeter", "editable_paths": ["workspace/greeter"], "check_ids": ["go-test"]}]
  },
  "assigned_step": 1,
  "workspace_files": ["greeter/greeter_test.go"]
}`)

	got := SanitizePromptInput("doer-result", raw, nil)
	for _, forbidden := range []string{"job_guid", "runtime_digest", "history", "schema_version", "source_revision"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("expected prompt to filter out %q, got:\n%s", forbidden, got)
		}
	}
	for _, want := range []string{
		"assigned_step: 1",
		"candidate_revision: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"summary: Write greeter",
		"editable_paths: workspace/greeter",
		"- greeter/greeter_test.go",
		"package greeter",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestSanitizePromptInputUsesLongerFenceForCode(t *testing.T) {
	raw := []byte("```go\ncode\n```")
	got := sanitizeMultiline(string(raw))
	if !strings.Contains(got, "```go") {
		t.Fatalf("plain multiline sanitization changed unexpectedly:\n%s", got)
	}
}
