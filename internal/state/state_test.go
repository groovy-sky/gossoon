package state

import (
	"testing"
	"time"
)

func testLimits() Limits {
	return Limits{MaxCycles: 20, MaxAttemptsPerStep: 3, MaxContractRevisions: 2}
}

func TestStateRequiresApprovalBeforeBaseline(t *testing.T) {
	state, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1, 0)
	for _, event := range []string{"contract_proposed", "review_approved", "baseline_valid"} {
		if err := state.Advance(event, "", testLimits(), now); err != nil {
			t.Fatal(err)
		}
	}
	if state.Phase != AwaitingApproval {
		t.Fatalf("phase = %s, want %s", state.Phase, AwaitingApproval)
	}
	if err := state.Advance("baseline_valid", "", testLimits(), now); err == nil {
		t.Fatal("expected baseline event before approval to fail")
	}
}

func TestStateBlocksAfterCycleLimit(t *testing.T) {
	state, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	state.CycleCount = 2
	limits := testLimits()
	limits.MaxCycles = 2
	if err := state.Advance("contract_proposed", "", limits, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if state.Phase != Blocked {
		t.Fatalf("phase = %s, want BLOCKED", state.Phase)
	}
}

func TestStateRejectsBranchMismatch(t *testing.T) {
	state, err := New("fixture", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	state.StateBranch = "main"
	if err := state.Validate(); err == nil {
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
		t.Fatalf("different task files generated the same GUID: %s", first)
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

func TestStateRequiresV2LabelTargets(t *testing.T) {
	checkpoint, err := New("issue-1", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.SchemaVersion = 1
	if err := checkpoint.Validate(); err == nil {
		t.Fatal("state v1 unexpectedly accepted")
	}
	checkpoint.SchemaVersion = 2
	checkpoint.PendingDispatch = &PendingDispatch{Target: "agent-doer.yml"}
	if err := checkpoint.Validate(); err == nil {
		t.Fatal("workflow dispatch target unexpectedly accepted")
	}
}

func TestStateSupportsCheckFailureAndNeedsChangesRetries(t *testing.T) {
	checkpoint, err := New("issue-2", "11111111-1111-1111-1111-111111111111", "abc")
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.IssueNumber = 2
	checkpoint.Step = 1
	checkpoint.TotalSteps = 1
	checkpoint.AttemptCount = 1
	now := time.Unix(1, 0)
	for _, event := range []string{"contract_proposed", "review_approved", "baseline_valid", "approve", "schedule_doer"} {
		if err := checkpoint.Advance(event, "", testLimits(), now); err != nil {
			t.Fatal(err)
		}
	}
	for _, event := range []string{"doer_claimed", "ready_for_verification", "checks_failed"} {
		if err := checkpoint.Advance(event, "", testLimits(), now); err != nil {
			t.Fatal(err)
		}
	}
	if checkpoint.Phase != NeedsChanges {
		t.Fatalf("phase after failed checks = %s", checkpoint.Phase)
	}
	checkpoint.AttemptCount++
	for _, event := range []string{"schedule_doer", "doer_claimed", "ready_for_verification", "checks_passed", "schedule_planner", "planner_claimed", "needs_changes"} {
		if err := checkpoint.Advance(event, "", testLimits(), now); err != nil {
			t.Fatal(err)
		}
	}
	if checkpoint.Phase != NeedsChanges {
		t.Fatalf("phase after implementation review = %s", checkpoint.Phase)
	}
}
