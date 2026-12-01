package controller

import (
	"fmt"

	"github.com/groovy-sky/gossoon/internal/evidence"
)

func AcceptEvidence(report evidence.Report, candidateRevision, contractHash string, expectedChecks []string, reviewApproved bool, protectedUnchanged bool) error {
	if err := evidence.Validate(report, candidateRevision, contractHash, expectedChecks); err != nil {
		return err
	}
	if !report.Passed {
		return fmt.Errorf("verification checks did not pass")
	}
	if !protectedUnchanged {
		return fmt.Errorf("protected paths changed")
	}
	if !reviewApproved {
		return fmt.Errorf("implementation review did not approve")
	}
	return nil
}
