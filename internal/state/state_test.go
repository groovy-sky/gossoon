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
