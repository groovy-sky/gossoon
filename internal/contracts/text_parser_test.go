package contracts

import (
	"strings"
	"testing"
)

func TestParseContractTextValidPlainText(t *testing.T) {
	task := Task{
		TaskID: "issue-2",
		Requirements: []string{
			"Implement a terminal-based Tetris game in Go under workspace/tetris.",
			"Support falling, rotation, movement, collision detection, line clearing, scoring, and game-over handling.",
		},
		SourceRevision: strings.Repeat("a", 40),
	}

	raw := `<think>Planning the contract...</think>
## STEP 1
summary: Implement core Tetris engine
editable_paths: workspace/tetris
check_ids: go-test, go-vet, module-tidy-check

## TEST T1
step: 1
command_id: go-test
baseline: fail
requirements: R1, R2

## FILE workspace/tetris/game_test.go
step: 1
command_id: go-test
` + "```go\n" + `package tetris

import "testing"

func TestGame(t *testing.T) {
	if false {
		t.Fatal("boom")
	}
}
` + "```\n"

	contract, err := ParseContractText(raw, task)
	if err != nil {
		t.Fatalf("ParseContractText failed: %v", err)
	}
	knownChecks := map[string]struct{}{
		"go-test":           {},
		"go-vet":            {},
		"module-tidy-check": {},
	}
	if err := contract.Validate(task, knownChecks); err != nil {
		t.Fatalf("parsed contract failed validation: %v", err)
	}
	if contract.TaskID != "issue-2" || len(contract.Requirements) != 2 {
		t.Fatalf("unexpected authoritative task metadata: %+v", contract)
	}
	if len(contract.TestFiles) != 1 || !strings.Contains(contract.TestFiles[0].Content, "func TestGame(t *testing.T)") {
		t.Fatalf("unexpected test files: %+v", contract.TestFiles)
	}
}

func TestParseContractTextCanonicalizesInvalidAndDuplicateTestIDs(t *testing.T) {
	task := Task{
		TaskID:         "issue-2",
		Requirements:   []string{"First.", "Second."},
		SourceRevision: strings.Repeat("a", 40),
	}

	raw := `## STEP 1
summary: Build feature
editable_paths: workspace/app
check_ids: go-test

## TEST
step: 1
command_id: go-test
baseline: fail
requirements: R1

## TEST
id: ,
step: 1
command_id: go-test
baseline: fail
requirements: R2

## FILE workspace/app/app_test.go
step: 1
` + "```go\npackage app\n```\n"

	contract, err := ParseContractText(raw, task)
	if err != nil {
		t.Fatalf("ParseContractText failed: %v", err)
	}
	if len(contract.AcceptanceTests) != 2 {
		t.Fatalf("expected 2 acceptance tests, got %d", len(contract.AcceptanceTests))
	}
	if contract.AcceptanceTests[0].ID != "T1" || contract.AcceptanceTests[1].ID != "T2" {
		t.Fatalf("expected canonical T1/T2 IDs, got %q and %q", contract.AcceptanceTests[0].ID, contract.AcceptanceTests[1].ID)
	}
	knownChecks := map[string]struct{}{"go-test": {}}
	if err := contract.Validate(task, knownChecks); err != nil {
		t.Fatalf("parsed contract failed validation: %v", err)
	}
}

func TestParseContractTextRejectsMissingSections(t *testing.T) {
	task := Task{
		TaskID:         "issue-2",
		Requirements:   []string{"First."},
		SourceRevision: strings.Repeat("a", 40),
	}
	if _, err := ParseContractText("Just some prose with no sections.", task); err == nil {
		t.Fatal("expected error when no contract sections are present")
	}
}
