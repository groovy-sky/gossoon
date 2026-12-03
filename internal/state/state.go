package state

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Phase string

const (
	Specifying         Phase = "SPECIFYING"
	ContractReview     Phase = "CONTRACT_REVIEW"
	BaselineValidation Phase = "BASELINE_VALIDATION"
	AwaitingApproval   Phase = "AWAITING_APPROVAL"
	ContractReady      Phase = "CONTRACT_READY"
	DispatchDoer       Phase = "DISPATCH_DOER"
	Implementing       Phase = "IMPLEMENTING"
	Verifying          Phase = "VERIFYING"
	NeedsChanges       Phase = "NEEDS_CHANGES"
	DoerDone           Phase = "DOER_DONE"
	DispatchPlanner    Phase = "DISPATCH_PLANNER"
	Evaluating         Phase = "EVALUATING"
	StepAccepted       Phase = "STEP_ACCEPTED"
	FinalVerification  Phase = "FINAL_VERIFICATION"
	Complete           Phase = "COMPLETE"
	Blocked            Phase = "BLOCKED"
)

type State struct {
	SchemaVersion     int               `json:"schema_version"`
	TaskID            string            `json:"task_id"`
	JobGUID           string            `json:"job_guid"`
	IssueNumber       int               `json:"issue_number"`
	StateBranch       string            `json:"state_branch"`
	CandidateBranch   string            `json:"candidate_branch"`
	Phase             Phase             `json:"phase"`
	Step              int               `json:"step"`
	TotalSteps        int               `json:"total_steps,omitempty"`
	CycleCount        int               `json:"cycle_count"`
	AttemptCount      int               `json:"attempt_count"`
	ContractRevision  int               `json:"contract_revision,omitempty"`
	ContractSHA256    string            `json:"contract_sha256,omitempty"`
	AcceptanceSHA256  string            `json:"acceptance_sha256,omitempty"`
	SourceRevision    string            `json:"source_revision,omitempty"`
	CandidateRevision string            `json:"candidate_revision,omitempty"`
	PromptRevision    string            `json:"prompt_revision,omitempty"`
	ProfileRevision   string            `json:"profile_revision,omitempty"`
	PolicyRevision    string            `json:"policy_revision,omitempty"`
	RuntimeDigest     string            `json:"runtime_digest,omitempty"`
	ModelDigest       string            `json:"model_digest,omitempty"`
	Provenance        map[string]string `json:"provenance,omitempty"`
	PendingDispatch   *PendingDispatch  `json:"pending_dispatch,omitempty"`
	NextAction        string            `json:"next_action,omitempty"`
	History           []Event           `json:"history"`
}

type PendingDispatch struct {
	Target           string `json:"target"`
	Timestamp        string `json:"timestamp"`
	IdempotencyKey   string `json:"idempotency_key"`
	ExpectedStateSHA string `json:"expected_state_sha"`
	DispatchAttempts int    `json:"dispatch_attempts,omitempty"`
}

type Event struct {
	Timestamp   string `json:"timestamp"`
	From        Phase  `json:"from"`
	To          Phase  `json:"to"`
	Event       string `json:"event"`
	Revision    int    `json:"revision"`
	EvidenceRef string `json:"evidence_ref,omitempty"`
	Actor       string `json:"actor,omitempty"`
}

type Limits struct {
	MaxCycles            int
	MaxAttemptsPerStep   int
	MaxContractRevisions int
}

var guidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func TaskGUID(taskData []byte) string {
	sum := sha256.Sum256(taskData)
	return guidFromSum(sum)
}

func IssueTaskID(issueNumber int) (string, error) {
	if issueNumber < 1 {
		return "", fmt.Errorf("issue_number must be positive")
	}
	return fmt.Sprintf("issue-%d", issueNumber), nil
}

func IssueGUID(repository string, issueNumber int) (string, error) {
	repository = strings.TrimSpace(repository)
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || issueNumber < 1 {
		return "", fmt.Errorf("invalid issue identity %q#%d", repository, issueNumber)
	}
	return TaskGUID([]byte(fmt.Sprintf("%s/%s#%d", parts[0], parts[1], issueNumber))), nil
}

func guidFromSum(sum [sha256.Size]byte) string {
	value := sum[:16]
	value[6] = (value[6] & 0x0f) | 0x50
	value[8] = (value[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

func New(taskID, jobGUID, sourceRevision string) (*State, error) {
	if !guidPattern.MatchString(jobGUID) {
		return nil, fmt.Errorf("job_guid %q is not a UUID", jobGUID)
	}
	if taskID == "" || strings.ContainsAny(taskID, "/\\") {
		return nil, fmt.Errorf("invalid task_id %q", taskID)
	}
	return &State{
		SchemaVersion:   2,
		TaskID:          taskID,
		JobGUID:         jobGUID,
		StateBranch:     "gossoon/state/" + jobGUID,
		CandidateBranch: "agent/" + taskID + "/" + jobGUID,
		Phase:           Specifying,
		SourceRevision:  sourceRevision,
		History:         []Event{},
	}, nil
}

func (s *State) Validate() error {
	if s.SchemaVersion != 2 {
		return fmt.Errorf("unsupported state schema %d", s.SchemaVersion)
	}
	if !guidPattern.MatchString(s.JobGUID) {
		return fmt.Errorf("invalid job_guid")
	}
	if s.StateBranch != "gossoon/state/"+s.JobGUID {
		return fmt.Errorf("state_branch does not match job_guid")
	}
	if s.CandidateBranch != "agent/"+s.TaskID+"/"+s.JobGUID {
		return fmt.Errorf("candidate_branch does not match task and job_guid")
	}
	issueTask := regexp.MustCompile(`^issue-([1-9][0-9]*)$`).FindStringSubmatch(s.TaskID)
	if s.IssueNumber < 0 || (issueTask != nil && fmt.Sprint(s.IssueNumber) != issueTask[1]) {
		return fmt.Errorf("issue_number does not match issue task_id")
	}
	if s.IssueNumber > 0 && issueTask == nil {
		return fmt.Errorf("issue_number is set on a non-issue task")
	}
	switch s.Phase {
	case Specifying, ContractReview, BaselineValidation, AwaitingApproval,
		ContractReady, DispatchDoer, Implementing, Verifying, NeedsChanges,
		DoerDone, DispatchPlanner, Evaluating, StepAccepted,
		FinalVerification, Complete, Blocked:
	default:
		return fmt.Errorf("unknown phase %q", s.Phase)
	}
	if s.PendingDispatch != nil {
		switch s.PendingDispatch.Target {
		case "gossoon:do", "gossoon:review":
		default:
			return fmt.Errorf("invalid pending dispatch target %q", s.PendingDispatch.Target)
		}
		if (s.PendingDispatch.Target == "gossoon:do" && s.Phase != DispatchDoer) ||
			(s.PendingDispatch.Target == "gossoon:review" && s.Phase != DispatchPlanner) {
			return fmt.Errorf("pending dispatch target %q does not match phase %s",
				s.PendingDispatch.Target, s.Phase)
		}
	}
	return nil
}

func (s *State) Advance(eventName, evidenceRef string, limits Limits, now time.Time) error {
	if err := s.Validate(); err != nil {
		return err
	}
	next, err := nextPhase(s, eventName, limits)
	if err != nil {
		if next == Blocked {
			s.recordTransition(Blocked, eventName, evidenceRef, now)
			return nil
		}
		return err
	}
	s.recordTransition(next, eventName, evidenceRef, now)
	return nil
}

func (s *State) recordTransition(next Phase, eventName, evidenceRef string, now time.Time) {
	from := s.Phase
	s.Phase = next
	s.CycleCount++
	s.History = append(s.History, Event{
		Timestamp:   now.UTC().Format(time.RFC3339),
		From:        from,
		To:          next,
		Event:       eventName,
		Revision:    len(s.History) + 1,
		EvidenceRef: evidenceRef,
	})
}

func nextPhase(s *State, event string, limits Limits) (Phase, error) {
	if event == "block" && s.Phase != Complete && s.Phase != Blocked {
		return Blocked, nil
	}
	if s.CycleCount >= limits.MaxCycles && event != "block" {
		return Blocked, fmt.Errorf("cycle limit exceeded")
	}
	switch s.Phase {
	case Specifying:
		switch event {
		case "contract_proposed":
			return ContractReview, nil
		case "block":
			return Blocked, nil
		}
	case ContractReview:
		switch event {
		case "review_approved":
			return BaselineValidation, nil
		case "review_rejected", "block":
			return eventPhase(event), nil
		}
	case AwaitingApproval:
		switch event {
		case "approve":
			return ContractReady, nil
		case "block":
			return Blocked, nil
		}
	case BaselineValidation:
		switch event {
		case "baseline_valid":
			return AwaitingApproval, nil
		case "baseline_invalid", "block":
			return Blocked, nil
		}
	case ContractReady:
		switch event {
		case "schedule_doer":
			return DispatchDoer, nil
		case "block":
			return Blocked, nil
		}
	case DispatchDoer:
		if event == "doer_claimed" {
			return Implementing, nil
		}
	case Implementing:
		switch event {
		case "ready_for_verification":
			return Verifying, nil
		case "contract_issue":
			if s.ContractRevision >= limits.MaxContractRevisions {
				return Blocked, nil
			}
			return AwaitingApproval, nil
		case "block":
			return Blocked, nil
		}
	case Verifying:
		switch event {
		case "checks_passed":
			return DoerDone, nil
		case "checks_failed":
			if s.AttemptCount >= limits.MaxAttemptsPerStep {
				return DoerDone, nil
			}
			return NeedsChanges, nil
		}
	case NeedsChanges:
		if event == "schedule_doer" {
			return DispatchDoer, nil
		}
	case DoerDone:
		if event == "schedule_planner" {
			return DispatchPlanner, nil
		}
	case DispatchPlanner:
		if event == "planner_claimed" {
			return Evaluating, nil
		}
	case Evaluating:
		switch event {
		case "step_accepted":
			if s.Step < s.TotalSteps {
				return StepAccepted, nil
			}
			return FinalVerification, nil
		case "needs_changes":
			return NeedsChanges, nil
		case "contract_issue":
			if s.ContractRevision >= limits.MaxContractRevisions {
				return Blocked, nil
			}
			return AwaitingApproval, nil
		case "block":
			return Blocked, nil
		}
	case StepAccepted:
		if event == "schedule_doer" {
			return DispatchDoer, nil
		}
	case FinalVerification:
		switch event {
		case "checks_passed":
			return Complete, nil
		case "checks_failed", "block":
			return Blocked, nil
		}
	case Complete, Blocked:
		return Phase(""), fmt.Errorf("terminal phase %s cannot transition", s.Phase)
	}
	return Phase(""), fmt.Errorf("event %q is invalid from %s", event, s.Phase)
}

func eventPhase(event string) Phase {
	if event == "review_rejected" || event == "block" {
		return Blocked
	}
	return Phase("")
}
