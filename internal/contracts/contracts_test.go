package contracts

import "testing"

func validContract() Contract {
	return Contract{
		SchemaVersion: 1,
		TaskID:        "fixture",
		Requirements:  []Requirement{{ID: "R1", Text: "The result is visible."}},
		AcceptanceTests: []AcceptanceTest{{
			ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1, Baseline: "pass",
		}},
		TestFiles: []TestFile{{
			Path: "workspace/fixture/behavior_test.go", Content: "package fixture\n", CommandID: "go-test", Step: 1,
		}},
		Steps: []Step{{
			ID: 1, Summary: "Implement fixture", EditablePaths: []string{"workspace"}, CheckIDs: []string{"go-test"},
		}},
	}
}

func TestContractValidationRejectsUnmappedRequirement(t *testing.T) {
	contract := validContract()
	contract.Requirements = append(contract.Requirements, Requirement{ID: "R2", Text: "Missing mapping."})
	task := Task{TaskID: "fixture", Requirements: []string{"The result is visible.", "Missing mapping."}, SourceRevision: "abc"}
	err := contract.Validate(task, map[string]struct{}{"go-test": {}})
	if err == nil {
		t.Fatal("expected unmapped requirement to fail")
	}
}

func TestContractValidationRejectsProtectedPath(t *testing.T) {
	contract := validContract()
	contract.Steps[0].EditablePaths = []string{".github"}
	task := Task{TaskID: "fixture", Requirements: []string{"The result is visible."}, SourceRevision: "abc"}
	err := contract.Validate(task, map[string]struct{}{"go-test": {}})
	if err == nil {
		t.Fatal("expected protected path to fail")
	}
}

func TestContractValidationAcceptsMappedContract(t *testing.T) {
	task := Task{TaskID: "fixture", Requirements: []string{"The result is visible."}, SourceRevision: "abc"}
	if err := validContract().Validate(task, map[string]struct{}{"go-test": {}}); err != nil {
		t.Fatal(err)
	}
}
