package evidence

import "testing"

func TestValidateRejectsStaleCandidateAndMissingChecks(t *testing.T) {
	report := Report{
		SchemaVersion: 1, CandidateRevision: "old", ContractSHA256: "contract", Passed: true,
		Checks: []CheckResult{{ID: "go-test", ExitCode: 0}},
	}

	if err := Validate(report, "new", "contract", []string{"go-test"}); err == nil {
		t.Fatal("expected stale candidate to fail")
	}
	report.CandidateRevision = "new"
	if err := Validate(report, "new", "contract", []string{"go-test", "go-vet"}); err == nil {
		t.Fatal("expected missing check to fail")
	}
}

func TestValidateRejectsForgedPassedFlag(t *testing.T) {
	report := Report{
		SchemaVersion: 1, CandidateRevision: "abc", ContractSHA256: "contract", Passed: true,
		Checks: []CheckResult{{ID: "go-test", ExitCode: 1}},
	}
	if err := Validate(report, "abc", "contract", []string{"go-test"}); err == nil {
		t.Fatal("expected inconsistent passed flag to fail")
	}
}
