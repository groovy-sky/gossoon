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
	if !strings.Contains(got, "task_id: issue-2") ||
		!strings.Contains(got, "- R1: Implement a terminal-based Tetris game.") ||
		!strings.Contains(got, "- R2: Support keyboard controls.") {
		t.Fatalf("unexpected normalized task text:\n%s", got)
	}
}

func TestSanitizePromptInputReviseContractUnescapesGoAndIncludesFeedback(t *testing.T) {
	raw := []byte(`{
  "task": {
    "task_id": "issue-2",
    "requirements": ["Build Tetris."],
    "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  },
  "previous_contract": {
    "schema_version": 1,
    "task_id": "issue-2",
    "requirements": [{"id": "R1", "text": "Build Tetris."}],
    "acceptance_tests": [
      {"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}
    ],
    "test_files": [
      {
        "path": "workspace/tetris/game_test.go",
        "content": "package tetris\\n\\nimport \"testing\"\\n\\nfunc TestGame(t *testing.T) {}\\n",
        "command_id": "go-test",
        "step": 1
      }
    ],
    "steps": [
      {"id": 1, "summary": "Implement game", "editable_paths": ["workspace/tetris"], "check_ids": ["go-test"]}
    ]
  },
  "review_feedback": {
    "verdict": "needs_changes",
    "findings": [
      {"requirement_id": "R1", "severity": "error", "summary": "Placeholder test only.", "file_path": "workspace/tetris/game_test.go"}
    ]
  }
}`)

	got := SanitizePromptInput("contract", raw, nil)
	if strings.Contains(got, "schema_version") || strings.Contains(got, "source_revision") {
		t.Fatalf("expected internal metadata to be filtered out, got:\n%s", got)
	}
	if strings.Contains(got, `\n`) {
		t.Fatalf("expected double-escaped Go test code to be unescaped, got:\n%s", got)
	}
	for _, want := range []string{
		"# Task",
		"# Review Feedback",
		"verdict: needs_changes",
		"- [error] R1 (workspace/tetris/game_test.go): Placeholder test only.",
		"# Previous Contract",
		"- Step 1: Implement game",
		"- T1: step=1, command_id=go-test, baseline=fail, requirements=R1",
		"### workspace/tetris/game_test.go (step=1, command_id=go-test)",
		"```go\npackage tetris\n\nimport \"testing\"\n\nfunc TestGame(t *testing.T) {}\n```",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, got)
		}
	}
}

func TestSanitizePromptInputDoerAndImplementationReviewFilterStateNoise(t *testing.T) {
	doerRaw := []byte(`{
  "state": {
    "schema_version": 2,
    "task_id": "issue-2",
    "job_guid": "f9396a44-c315-5b11-aacb-ed4cffeb81bd",
    "phase": "DISPATCH_DOER",
    "step": 1,
    "total_steps": 2,
    "candidate_revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
    "runtime_digest": "sha256:secretnoise",
    "history": [{"timestamp": "2026-01-01T00:00:00Z", "from": "SPECIFYING", "to": "DISPATCH_DOER", "event": "approve"}]
  },
  "task": {
    "task_id": "issue-2",
    "requirements": ["Return a greeting."],
    "source_revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
  },
  "contract": {
    "schema_version": 1,
    "task_id": "issue-2",
    "requirements": [{"id": "R1", "text": "Return a greeting."}],
    "acceptance_tests": [{"id": "T1", "command_id": "go-test", "requirement_ids": ["R1"], "step": 1, "baseline": "fail"}],
    "test_files": [{"path": "workspace/greeter/greeter_test.go", "content": "package greeter\n", "command_id": "go-test", "step": 1}],
    "steps": [{"id": 1, "summary": "Write greeter", "editable_paths": ["workspace/greeter"], "check_ids": ["go-test"]}]
  },
  "assigned_step": 1,
  "workspace_files": ["workspace/greeter/greeter_test.go"]
}`)

	doerOut := SanitizePromptInput("doer-result", doerRaw, nil)
	for _, forbidden := range []string{"job_guid", "runtime_digest", "history", "schema_version", "source_revision"} {
		if strings.Contains(doerOut, forbidden) {
			t.Errorf("expected doer prompt to filter out %q, got:\n%s", forbidden, doerOut)
		}
	}
	for _, want := range []string{
		"assigned_step: 1",
		"candidate_revision: bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		"summary: Write greeter",
		"editable_paths: workspace/greeter",
		"- workspace/greeter/greeter_test.go",
	} {
		if !strings.Contains(doerOut, want) {
			t.Errorf("expected doer prompt to contain %q, got:\n%s", want, doerOut)
		}
	}

	reviewRaw := []byte(`{
  "state": {
    "schema_version": 2,
    "job_guid": "f9396a44-c315-5b11-aacb-ed4cffeb81bd",
    "phase": "DISPATCH_PLANNER",
    "step": 1,
    "total_steps": 2,
    "attempt_count": 1,
    "history": [{"event": "doer_done"}]
  },
  "task": {"task_id": "issue-2", "requirements": ["Return a greeting."]},
  "contract": {
    "steps": [{"id": 1, "summary": "Write greeter", "editable_paths": ["workspace/greeter"], "check_ids": ["go-test"]}]
  },
  "step": 1,
  "candidate_diff": "diff --git a/x b/x\n+` + "```" + `go\n+code\n+` + "```" + `"
}`)
	reviewOut := SanitizePromptInput("review", reviewRaw, nil)
	if strings.Contains(reviewOut, "job_guid") || strings.Contains(reviewOut, "history") {
		t.Fatalf("expected review prompt to filter out state noise, got:\n%s", reviewOut)
	}
	if !strings.Contains(reviewOut, "step: 1 of 2") || !strings.Contains(reviewOut, "````diff\n") {
		t.Fatalf("expected safe code fence and step summary in review prompt, got:\n%s", reviewOut)
	}
}
