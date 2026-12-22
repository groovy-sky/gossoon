package state

import (
	"testing"
	"time"
)

func testLimits() Limits {
	return Limits{MaxCycles: 20, MaxAttemptsPerStep: 3, MaxContractRevisions: 2}
}

func TestStateRequiresApprovalBeforeImplementation(t *testing.T) {
	checkpoint, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1, 0)
	if err := checkpoint.Advance("plan_ready", "", testLimits(), now); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != AwaitingApproval {
		t.Fatalf("phase = %s, want %s", checkpoint.Phase, AwaitingApproval)
	}
	if err := checkpoint.Advance("verification_ready", "", testLimits(), now); err == nil {
		t.Fatal("expected implementation transition before approval to fail")
	}
	if err := checkpoint.Advance("approve", "", testLimits(), now); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != Implementing {
		t.Fatalf("phase = %s, want %s", checkpoint.Phase, Implementing)
	}
}

func TestStateCompletesOnlyAfterVerification(t *testing.T) {
	checkpoint, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1, 0)
	for _, event := range []string{"plan_ready", "approve", "step_passed", "verification_ready", "checks_passed"} {
		if err := checkpoint.Advance(event, "", testLimits(), now); err != nil {
			t.Fatal(err)
		}
	}
	if checkpoint.Phase != Complete {
		t.Fatalf("phase = %s, want %s", checkpoint.Phase, Complete)
	}
}

func TestStateBlocksAfterCycleLimit(t *testing.T) {
	checkpoint, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.CycleCount = 2
	limits := testLimits()
	limits.MaxCycles = 2
	if err := checkpoint.Advance("plan_ready", "", limits, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Phase != Blocked {
		t.Fatalf("phase = %s, want BLOCKED", checkpoint.Phase)
	}
}

func TestStateRejectsBranchMismatch(t *testing.T) {
	checkpoint, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.StateBranch = "main"
	if err := checkpoint.Validate(); err == nil {
		t.Fatal("expected state branch mismatch to fail")
	}
}

func TestTaskGUIDIsDeterministicAndUsesTaskBytes(t *testing.T) {
	first := TaskGUID([]byte(`{"task_id":"tetris"}`))
	second := TaskGUID([]byte(`{"task_id":"tetris"}`))
	changed := TaskGUID([]byte(`{"task_id":"tetris-2"}`))
	if first != second {
		t.Fatalf("same task generated different GUIDs: %s and %s", first, second)
	}
	if first == changed {
		t.Fatal("different task files generated the same GUID")
	}
	if !guidPattern.MatchString(first) {
		t.Fatalf("task GUID %q is not UUID-shaped", first)
	}
}

func TestIssueIdentityUsesRepositoryAndNumber(t *testing.T) {
	first, err := IssueGUID("owner/repo", 12)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := IssueGUID("owner/repo", 12)
	changed, _ := IssueGUID("owner/other", 12)
	if first != second || first == changed {
		t.Fatalf("first=%s second=%s changed=%s", first, second, changed)
	}
	taskID, err := IssueTaskID(12)
	if err != nil || taskID != "issue-12" {
		t.Fatalf("task_id=%q err=%v", taskID, err)
	}
}

func TestStateRejectsOldSchema(t *testing.T) {
	checkpoint, err := New("issue-1", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.SchemaVersion = 2
	if err := checkpoint.Validate(); err == nil {
		t.Fatal("state v2 unexpectedly accepted")
	}
}
