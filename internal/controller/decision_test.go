package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/groovy-sky/gossoon/internal/evidence"
)

func TestAcceptEvidenceRequiresChecksAndReview(t *testing.T) {
	report := evidence.Report{
		SchemaVersion: 1, CandidateRevision: "abc", ContractSHA256: "contract", Passed: true,
		Checks: []evidence.CheckResult{{ID: "go-test", ExitCode: 0}},
	}

	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true, true); err != nil {
		t.Fatal(err)
	}
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, false, true); err == nil {
		t.Fatal("expected review requirement")
	}
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true, false); err == nil {
		t.Fatal("expected protected path requirement")
	}
}

func TestMaterializeAcceptanceRejectsSymlinkParent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "workspace")); err != nil {
		t.Fatal(err)
	}
	contractPath := filepath.Join(root, "contract.json")
	contract := `{"schema_version":1,"task_id":"task","requirements":[{"id":"R","text":"x"}],"acceptance_tests":[{"id":"T","command_id":"go-test","requirement_ids":["R"],"step":1,"baseline":"pass"}],"test_files":[{"path":"workspace/test.go","content":"package x","command_id":"go-test","step":1}],"steps":[{"id":1,"summary":"x","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
	if err := os.WriteFile(contractPath, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MaterializeAcceptance(contractPath, root, 1); err == nil {
		t.Fatal("expected symlink parent to fail")
	}
}

func TestMaterializeAcceptanceHonorsStepActivation(t *testing.T) {
	root := t.TempDir()
	contractPath := filepath.Join(root, "contract.json")
	contract := `{"schema_version":1,"task_id":"task","requirements":[{"id":"R","text":"x"}],"acceptance_tests":[{"id":"T","command_id":"go-test","requirement_ids":["R"],"step":1,"baseline":"pass"}],"test_files":[{"path":"workspace/one_test.go","content":"package one","command_id":"go-test","step":1},{"path":"workspace/two_test.go","content":"package two","command_id":"go-test","step":2}],"steps":[{"id":1,"summary":"one","editable_paths":["workspace"],"check_ids":["go-test"]},{"id":2,"summary":"two","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
	if !json.Valid([]byte(contract)) {
		t.Fatal("test contract is invalid JSON")
	}
	if err := os.WriteFile(contractPath, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MaterializeAcceptance(contractPath, root, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace", "one_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace", "two_test.go")); !os.IsNotExist(err) {
		t.Fatalf("future-step test materialized: %v", err)
	}
}
