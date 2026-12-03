package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/evidence"
	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/state"
)

type PersistInitialOptions struct {
	Root             string
	TaskPath         string
	OriginalTaskPath string
	ContractPath     string
	ReviewPath       string
	EvidencePath     string
	SourceSHA        string
	JobGUID          string
	RuntimeDigest    string
	ModelDigest      string
	DoerModelDigest  string
	ControllerDigest string
	Repository       string
	IssueNumber      int
	RunURL           string
}

func PersistInitial(ctx context.Context, client gh.Client, options PersistInitialOptions) (string, error) {
	assets, err := Load(options.Root)
	if err != nil {
		return "", err
	}
	task, contract, err := ValidateContract(options.TaskPath, options.ContractPath)
	if err != nil {
		return "", err
	}
	if task.SourceRevision != options.SourceSHA {
		return "", fmt.Errorf("task source revision %q differs from base %q", task.SourceRevision, options.SourceSHA)
	}
	originalTaskData, err := os.ReadFile(options.OriginalTaskPath)
	if err != nil {
		return "", fmt.Errorf("read original task: %w", err)
	}
	var originalTask contracts.Task
	if err := config.Decode(originalTaskData, &originalTask); err != nil {
		return "", err
	}
	if err := originalTask.Validate(); err != nil {
		return "", err
	}
	if originalTask.TaskID != task.TaskID ||
		!reflect.DeepEqual(originalTask.Requirements, task.Requirements) ||
		!reflect.DeepEqual(originalTask.Attachments, task.Attachments) {
		return "", fmt.Errorf("processed task changed content from the original task file")
	}
	derivedJobGUID := state.TaskGUID(originalTaskData)
	if options.IssueNumber > 0 {
		derivedJobGUID, err = state.IssueGUID(options.Repository, options.IssueNumber)
		if err != nil {
			return "", err
		}
		expectedTaskID, err := state.IssueTaskID(options.IssueNumber)
		if err != nil {
			return "", err
		}
		if task.TaskID != expectedTaskID {
			return "", fmt.Errorf("task_id %q does not match issue %d", task.TaskID, options.IssueNumber)
		}
	}
	if options.JobGUID != derivedJobGUID {
		return "", fmt.Errorf("job_guid %q does not match task file hash-derived GUID %q", options.JobGUID, derivedJobGUID)
	}
	var review contracts.Review
	if err := config.DecodeFile(options.ReviewPath, &review); err != nil {
		return "", err
	}
	if err := review.Validate(); err != nil {
		return "", err
	}
	if review.Verdict != "approve" {
		return "", fmt.Errorf("contract review verdict is %q", review.Verdict)
	}
	var report evidence.Report
	if err := config.DecodeFile(options.EvidencePath, &report); err != nil {
		return "", err
	}
	contractHash, err := evidence.HashFile(options.ContractPath)
	if err != nil {
		return "", err
	}
	checks := activationChecks(contract, 0)
	if err := evidence.Validate(report, report.CandidateRevision, contractHash, checks); err != nil {
		return "", err
	}
	if report.CandidateRevision != "main-"+options.SourceSHA && report.CandidateRevision != options.SourceSHA {
		return "", fmt.Errorf("baseline evidence candidate %q is not source revision", report.CandidateRevision)
	}
	if err := validateBaselineChecks(contract, report); err != nil {
		return "", err
	}
	mainRef, err := client.Ref(ctx, "main")
	if err != nil {
		return "", err
	}
	if mainRef.Object.SHA != options.SourceSHA {
		return "", fmt.Errorf("main moved after inference: expected %q, found %q", options.SourceSHA, mainRef.Object.SHA)
	}
	checkpoint, err := state.New(task.TaskID, options.JobGUID, options.SourceSHA)
	if err != nil {
		return "", err
	}
	checkpoint.TotalSteps = len(contract.Steps)
	checkpoint.IssueNumber = options.IssueNumber
	checkpoint.ContractRevision = 1
	checkpoint.ContractSHA256 = contractHash
	checkpoint.AcceptanceSHA256 = AcceptanceHash(contract)
	checkpoint.CandidateRevision = options.SourceSHA
	checkpoint.RuntimeDigest = options.RuntimeDigest
	checkpoint.ModelDigest = options.ModelDigest
	checkpoint.PromptRevision, err = hashControlFile(options.Root, "prompts/planner.txt")
	if err != nil {
		return "", err
	}
	checkpoint.ProfileRevision, err = hashControlFile(options.Root, "profiles/planner.json")
	if err != nil {
		return "", err
	}
	checkpoint.PolicyRevision, err = hashPolicy(options.Root)
	if err != nil {
		return "", err
	}
	checkpoint.Provenance = make(map[string]string)
	for role, file := range map[string]string{
		"planner_prompt":                "prompts/planner.txt",
		"contract_reviewer_prompt":      "prompts/contract-reviewer.txt",
		"doer_prompt":                   "prompts/doer.txt",
		"implementation_review_prompt":  "prompts/implementation-reviewer.txt",
		"planner_profile":               "profiles/planner.json",
		"contract_reviewer_profile":     "profiles/contract-reviewer.json",
		"doer_profile":                  "profiles/executor.json",
		"implementation_review_profile": "profiles/implementation-reviewer.json",
	} {
		hash, err := hashControlFile(options.Root, file)
		if err != nil {
			return "", err
		}
		checkpoint.Provenance[role] = hash
	}
	checkpoint.Provenance["planner_model_image"] = options.ModelDigest
	checkpoint.Provenance["doer_model_image"] = options.DoerModelDigest
	checkpoint.Provenance["runtime_image"] = options.RuntimeDigest
	checkpoint.Provenance["controller_image"] = options.ControllerDigest
	checkpoint.Provenance["task_file_sha256"] = evidence.HashBytes(originalTaskData)
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	for _, event := range []string{"contract_proposed", "review_approved", "baseline_valid"} {
		if err := checkpoint.Advance(event, "evidence/"+event+".json", limits, time.Now()); err != nil {
			return "", err
		}
	}
	checkpoint.NextAction = "await maintainer approval"
	if err := checkpoint.Validate(); err != nil {
		return "", err
	}
	if err := client.CreateBranch(ctx, checkpoint.CandidateBranch, options.SourceSHA); err != nil {
		return "", fmt.Errorf("create candidate branch: %w", err)
	}
	contractData, err := os.ReadFile(options.ContractPath)
	if err != nil {
		return "", err
	}
	taskData, err := os.ReadFile(options.TaskPath)
	if err != nil {
		return "", err
	}
	reviewData, err := os.ReadFile(options.ReviewPath)
	if err != nil {
		return "", err
	}
	evidenceData, err := os.ReadFile(options.EvidencePath)
	if err != nil {
		return "", err
	}
	stateData, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return "", err
	}
	commitSHA, err := client.CreateOrphanBranch(ctx, checkpoint.StateBranch,
		"gossoon: freeze contract for "+task.TaskID,
		append([]gh.File{
			{Path: "requirements.json", Content: taskData},
			{Path: "task-source.json", Content: originalTaskData},
			{Path: "contract.json", Content: contractData},
			{Path: "PLAN.md", Content: []byte(renderStatePlan(*checkpoint))},
			{Path: "state.json", Content: append(stateData, '\n')},
			{Path: "reviews/contract-review.json", Content: reviewData},
			{Path: "evidence/baseline.json", Content: evidenceData},
		}, acceptanceFiles(contract)...))
	if err != nil {
		return "", err
	}

	if checkpoint.IssueNumber > 0 {
		if err := signalIssue(ctx, client, *checkpoint, commitSHA, options.RunURL,
			"gossoon:awaiting-approval", &contract); err != nil {
			return "", err
		}
	}
	return commitSHA, nil
}

func acceptanceFiles(contract contracts.Contract) []gh.File {
	files := make([]gh.File, 0, len(contract.TestFiles))
	for _, test := range contract.TestFiles {
		name := strings.ReplaceAll(test.Path, "/", "__")
		files = append(files, gh.File{
			Path:    "acceptance/" + evidence.HashBytes([]byte(test.Path))[:16] + "-" + filepath.Base(name),
			Content: []byte(test.Content),
		})
	}
	return files
}

type PersistApprovalOptions struct {
	JobGUID          string
	ExpectedStateSHA string
	ControlRoot      string
	Actor            string
	RunURL           string
}

func PersistApproval(ctx context.Context, client gh.Client, options PersistApprovalOptions) (string, error) {
	assets, err := Load(options.ControlRoot)
	if err != nil {
		return "", err
	}
	branch := "gossoon/state/" + options.JobGUID
	ref, err := client.Ref(ctx, branch)
	if err != nil {
		return "", err
	}
	if ref.Object.SHA != options.ExpectedStateSHA {
		return "", fmt.Errorf("state ref moved: expected %q, found %q", options.ExpectedStateSHA, ref.Object.SHA)
	}
	data, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "state.json")
	if err != nil {
		return "", err
	}
	var checkpoint state.State
	if err := config.Decode(data, &checkpoint); err != nil {
		return "", err
	}
	if checkpoint.JobGUID != options.JobGUID || checkpoint.Phase != state.AwaitingApproval {
		return "", fmt.Errorf("state is not awaiting approval")
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	if err := checkpoint.Advance("approve", "", limits, time.Now()); err != nil {
		return "", err
	}
	if len(checkpoint.History) > 0 {
		checkpoint.History[len(checkpoint.History)-1].Actor = options.Actor
	}
	checkpoint.Step = 1
	checkpoint.AttemptCount = 1
	if err := checkpoint.Advance("schedule_doer", "", limits, time.Now()); err != nil {
		return "", err
	}
	key := fmt.Sprintf("%s:%s:%d:%d", checkpoint.JobGUID, "doer", checkpoint.Step, checkpoint.CycleCount)
	checkpoint.PendingDispatch = &state.PendingDispatch{
		Target: "gossoon:do", Timestamp: time.Now().UTC().Format(time.RFC3339),
		IdempotencyKey: key, ExpectedStateSHA: options.ExpectedStateSHA, DispatchAttempts: 1,
	}
	checkpoint.NextAction = "signal assigned step"
	stateData, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return "", err
	}
	newSHA, err := client.CommitFiles(ctx, branch, options.ExpectedStateSHA, "gossoon: approve contract and assign step 1", []gh.File{
		{Path: "state.json", Content: append(stateData, '\n')},
		{Path: "PLAN.md", Content: []byte(renderStatePlan(checkpoint))},
	})
	if err != nil {
		return "", err
	}
	if err := signalIssue(ctx, client, checkpoint, newSHA, options.RunURL, "gossoon:do", nil); err != nil {
		return "", err
	}
	return newSHA, nil
}

type PersistStepOptions struct {
	ControlRoot      string
	CandidateRoot    string
	JobGUID          string
	ExpectedStateSHA string
	ProposalPath     string
	EvidencePath     string
	RunURL           string
}

func PersistStep(ctx context.Context, client gh.Client, options PersistStepOptions) (string, error) {
	assets, err := Load(options.ControlRoot)
	if err != nil {
		return "", err
	}
	stateBranch := "gossoon/state/" + options.JobGUID
	stateRef, err := client.Ref(ctx, stateBranch)
	if err != nil {
		return "", err
	}
	if stateRef.Object.SHA != options.ExpectedStateSHA {
		return "", fmt.Errorf("state ref moved: expected %q, found %q", options.ExpectedStateSHA, stateRef.Object.SHA)
	}
	stateData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "state.json")
	if err != nil {
		return "", err
	}
	var checkpoint state.State
	if err := config.Decode(stateData, &checkpoint); err != nil {
		return "", err
	}
	if checkpoint.JobGUID != options.JobGUID || checkpoint.Phase != state.DispatchDoer {
		return "", fmt.Errorf("state %s is not awaiting a doer claim", checkpoint.Phase)
	}
	contractData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "contract.json")
	if err != nil {
		return "", err
	}
	contractPath := filepath.Join(os.TempDir(), fmt.Sprintf("gossoon-contract-%s.json", options.JobGUID))
	if err := os.WriteFile(contractPath, contractData, 0o600); err != nil {
		return "", err
	}
	defer os.Remove(contractPath)
	var contract contracts.Contract
	if err := config.Decode(contractData, &contract); err != nil {
		return "", err
	}
	contractHash := evidence.HashBytes(contractData)
	if contractHash != checkpoint.ContractSHA256 {
		return "", fmt.Errorf("frozen contract hash changed")
	}
	var proposal contracts.DoerResult
	if err := config.DecodeFile(options.ProposalPath, &proposal); err != nil {
		return "", err
	}
	if err := proposal.Validate(); err != nil {
		return "", err
	}
	if proposal.Status != "ready_for_verification" {
		return "", fmt.Errorf("proposal status %q has no candidate commit", proposal.Status)
	}
	var report evidence.Report
	if err := config.DecodeFile(options.EvidencePath, &report); err != nil {
		return "", err
	}
	treeHash, err := evidence.HashTree(options.CandidateRoot)
	if err != nil {
		return "", err
	}
	expectedChecks := activationChecksForStep(contract, checkpoint.Step)
	if err := evidence.Validate(report, treeHash, contractHash, expectedChecks); err != nil {
		return "", err
	}
	if err := compareProtectedTrees(options.ControlRoot, options.CandidateRoot, assets.Protected); err != nil {
		return "", err
	}
	if checkpoint.Step < 1 || checkpoint.Step > len(contract.Steps) {
		return "", fmt.Errorf("state step %d is outside contract", checkpoint.Step)
	}
	candidateRef, err := client.Ref(ctx, checkpoint.CandidateBranch)
	if err != nil {
		return "", err
	}
	if candidateRef.Object.SHA != checkpoint.CandidateRevision {
		return "", fmt.Errorf("candidate ref moved: expected %q, found %q", checkpoint.CandidateRevision, candidateRef.Object.SHA)
	}
	files := make([]gh.File, 0, len(proposal.Edits))
	seen := map[string]bool{}
	for _, edit := range proposal.Edits {
		if seen[edit.FilePath] {
			return "", fmt.Errorf("proposal edits %q more than once", edit.FilePath)
		}
		seen[edit.FilePath] = true
		data, err := os.ReadFile(filepath.Join(options.CandidateRoot, filepath.FromSlash(edit.FilePath)))
		if err != nil {
			return "", fmt.Errorf("read applied edit %s: %w", edit.FilePath, err)
		}
		files = append(files, gh.File{Path: edit.FilePath, Content: data})
	}
	if len(files) == 0 {
		return "", fmt.Errorf("ready proposal has no edits")
	}
	candidateSHA, err := client.CommitFiles(ctx, checkpoint.CandidateBranch, checkpoint.CandidateRevision,
		fmt.Sprintf("gossoon: step %d attempt %d", checkpoint.Step, checkpoint.AttemptCount), files)
	if err != nil {
		return "", err
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	currentAttempt := checkpoint.AttemptCount
	for _, event := range []string{"doer_claimed", "ready_for_verification"} {
		if err := checkpoint.Advance(event, "", limits, time.Now()); err != nil {
			return "", err
		}
	}
	target := ""
	if report.Passed {
		for _, event := range []string{"checks_passed", "schedule_planner"} {
			if err := checkpoint.Advance(event, "evidence/"+stepEvidenceName(checkpoint.Step, checkpoint.AttemptCount), limits, time.Now()); err != nil {
				return "", err
			}
		}
		target = "gossoon:review"
	} else if checkpoint.AttemptCount < assets.Limits.MaxAttemptsPerStep {
		if err := checkpoint.Advance("checks_failed", "", limits, time.Now()); err != nil {
			return "", err
		}
		checkpoint.AttemptCount++
		if err := checkpoint.Advance("schedule_doer", "", limits, time.Now()); err != nil {
			return "", err
		}
		target = "gossoon:do"
	} else {
		for _, event := range []string{"checks_failed", "schedule_planner"} {
			if err := checkpoint.Advance(event, "", limits, time.Now()); err != nil {
				return "", err
			}
		}
		target = "gossoon:review"
	}
	checkpoint.CandidateRevision = candidateSHA
	key := fmt.Sprintf("%s:%s:%d:%d", checkpoint.JobGUID, target, checkpoint.Step, checkpoint.CycleCount)
	checkpoint.PendingDispatch = &state.PendingDispatch{
		Target: target, Timestamp: time.Now().UTC().Format(time.RFC3339),
		IdempotencyKey: key, ExpectedStateSHA: options.ExpectedStateSHA, DispatchAttempts: 1,
	}
	checkpoint.NextAction = "signal " + target
	updatedState, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return "", err
	}
	proposalData, err := os.ReadFile(options.ProposalPath)
	if err != nil {
		return "", err
	}
	evidenceData, err := os.ReadFile(options.EvidencePath)
	if err != nil {
		return "", err
	}
	baseName := stepEvidenceName(checkpoint.Step, currentAttempt)
	stateSHA, err := client.CommitFiles(ctx, stateBranch, options.ExpectedStateSHA, "gossoon: persist verified step", []gh.File{
		{Path: "state.json", Content: append(updatedState, '\n')},
		{Path: "PLAN.md", Content: []byte(renderStatePlan(checkpoint))},
		{Path: "evidence/" + baseName, Content: evidenceData},
		{Path: "proposals/" + baseName, Content: proposalData},
	})
	if err != nil {
		return "", err
	}
	if err := signalIssue(ctx, client, checkpoint, stateSHA, options.RunURL, target, nil); err != nil {
		return "", err
	}
	return stateSHA, nil
}

type PersistEvaluationOptions struct {
	ControlRoot      string
	CandidateRoot    string
	JobGUID          string
	ExpectedStateSHA string
	ReviewPath       string
	EvidencePath     string
	RunURL           string
}

func PersistEvaluation(ctx context.Context, client gh.Client, options PersistEvaluationOptions) (string, error) {
	assets, err := Load(options.ControlRoot)
	if err != nil {
		return "", err
	}
	stateBranch := "gossoon/state/" + options.JobGUID
	stateRef, err := client.Ref(ctx, stateBranch)
	if err != nil {
		return "", err
	}
	if stateRef.Object.SHA != options.ExpectedStateSHA {
		return "", fmt.Errorf("state ref moved: expected %q, found %q", options.ExpectedStateSHA, stateRef.Object.SHA)
	}
	stateData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "state.json")
	if err != nil {
		return "", err
	}
	var checkpoint state.State
	if err := config.Decode(stateData, &checkpoint); err != nil {
		return "", err
	}
	if checkpoint.JobGUID != options.JobGUID || checkpoint.Phase != state.DispatchPlanner {
		return "", fmt.Errorf("state %s is not awaiting planner evaluation", checkpoint.Phase)
	}
	contractData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "contract.json")
	if err != nil {
		return "", err
	}
	contractHash := evidence.HashBytes(contractData)
	if contractHash != checkpoint.ContractSHA256 {
		return "", fmt.Errorf("frozen contract hash changed")
	}
	var contract contracts.Contract
	if err := config.Decode(contractData, &contract); err != nil {
		return "", err
	}
	var review contracts.Review
	if err := config.DecodeFile(options.ReviewPath, &review); err != nil {
		return "", err
	}
	if err := review.Validate(); err != nil {
		return "", err
	}
	var report evidence.Report
	if err := config.DecodeFile(options.EvidencePath, &report); err != nil {
		return "", err
	}
	expectedChecks := activationChecksForStep(contract, checkpoint.Step)
	if err := evidence.Validate(report, checkpoint.CandidateRevision, contractHash, expectedChecks); err != nil {
		return "", err
	}
	if err := compareProtectedTrees(options.ControlRoot, options.CandidateRoot, assets.Protected); err != nil {
		return "", err
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	if err := checkpoint.Advance("planner_claimed", "", limits, time.Now()); err != nil {
		return "", err
	}
	evaluatedStep := checkpoint.Step
	evaluatedAttempt := checkpoint.AttemptCount
	target := ""
	switch review.Verdict {
	case "approve":
		if err := checkpoint.Advance("step_accepted", "", limits, time.Now()); err != nil {
			return "", err
		}
		if !report.Passed {
			return "", fmt.Errorf("review approved but verification failed")
		}
		switch checkpoint.Phase {
		case state.StepAccepted:
			checkpoint.Step++
			checkpoint.AttemptCount = 1
			if err := checkpoint.Advance("schedule_doer", "", limits, time.Now()); err != nil {
				return "", err
			}
			target = "gossoon:do"
		case state.FinalVerification:
			if err := checkpoint.Advance("checks_passed", "evidence/final.json", limits, time.Now()); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("unexpected post-review phase %s", checkpoint.Phase)
		}
	case "needs_changes":
		if checkpoint.AttemptCount >= assets.Limits.MaxAttemptsPerStep {
			if err := checkpoint.Advance("block", "review/implementation.json", limits, time.Now()); err != nil {
				return "", err
			}
		} else {
			if err := checkpoint.Advance("needs_changes", "", limits, time.Now()); err != nil {
				return "", err
			}
			checkpoint.AttemptCount++
			if err := checkpoint.Advance("schedule_doer", "", limits, time.Now()); err != nil {
				return "", err
			}
			target = "gossoon:do"
		}
	case "contract_issue":
		if err := checkpoint.Advance("contract_issue", "review/implementation.json", limits, time.Now()); err != nil {
			return "", err
		}
	case "blocked":
		if err := checkpoint.Advance("block", "review/implementation.json", limits, time.Now()); err != nil {
			return "", err
		}
	}
	phaseLabel := ""
	switch checkpoint.Phase {
	case state.Complete:
		phaseLabel = "gossoon:done"
	case state.Blocked:
		phaseLabel = "gossoon:blocked"
	case state.AwaitingApproval:
		phaseLabel = "gossoon:awaiting-approval"
	}
	checkpoint.NextAction = "task " + strings.ToLower(string(checkpoint.Phase))
	key := ""
	if target != "" {
		key = fmt.Sprintf("%s:%s:%d:%d", checkpoint.JobGUID, target, checkpoint.Step, checkpoint.CycleCount)
		checkpoint.PendingDispatch = &state.PendingDispatch{
			Target: target, Timestamp: time.Now().UTC().Format(time.RFC3339),
			IdempotencyKey: key, ExpectedStateSHA: options.ExpectedStateSHA, DispatchAttempts: 1,
		}
		checkpoint.NextAction = "signal " + target
		phaseLabel = target
	} else {
		checkpoint.PendingDispatch = nil
	}
	stateBytes, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return "", err
	}
	reviewBytes, err := os.ReadFile(options.ReviewPath)
	if err != nil {
		return "", err
	}
	evidenceBytes, err := os.ReadFile(options.EvidencePath)
	if err != nil {
		return "", err
	}
	reviewName := fmt.Sprintf("reviews/implementation-step-%02d.json", evaluatedStep)
	stateSHA, err := client.CommitFiles(ctx, stateBranch, options.ExpectedStateSHA, "gossoon: persist implementation review", []gh.File{
		{Path: "state.json", Content: append(stateBytes, '\n')},
		{Path: "PLAN.md", Content: []byte(renderStatePlan(checkpoint))},
		{Path: reviewName, Content: reviewBytes},
		{Path: "evidence/evaluation-" + stepEvidenceName(evaluatedStep, evaluatedAttempt), Content: evidenceBytes},
	})
	if err != nil {
		return "", err
	}
	if checkpoint.Phase == state.Complete && checkpoint.IssueNumber > 0 {
		_, err := client.CreatePullRequest(ctx, checkpoint.CandidateBranch,
			"Gossoon: complete "+checkpoint.TaskID,
			fmt.Sprintf("Closes #%d\n\nAutomated implementation for `%s`.", checkpoint.IssueNumber, checkpoint.TaskID))
		if err != nil {
			return "", fmt.Errorf("create completion pull request: %w", err)
		}
	}
	if phaseLabel != "" {
		if err := signalIssue(ctx, client, checkpoint, stateSHA, options.RunURL, phaseLabel, &contract); err != nil {
			return "", err
		}
	}
	return stateSHA, nil
}

func activationChecks(contract contracts.Contract, step int) []string {
	seen := map[string]bool{}
	var ids []string
	for _, test := range contract.AcceptanceTests {
		if step == 0 || test.Step <= step {
			seen[test.CommandID] = true
		}
	}
	for id := range seen {
		ids = append(ids, id)
	}
	return ids
}

func activationChecksForStep(contract contracts.Contract, step int) []string {
	seen := map[string]bool{}
	var ids []string
	if step < 1 || step > len(contract.Steps) {
		return ids
	}
	for _, id := range contract.Steps[step-1].CheckIDs {
		seen[id] = true
	}
	for _, test := range contract.AcceptanceTests {
		if test.Step <= step {
			seen[test.CommandID] = true
		}
	}
	for id := range seen {
		ids = append(ids, id)
	}
	return ids
}

func stepEvidenceName(step, attempt int) string {
	return fmt.Sprintf("step-%02d-attempt-%02d.json", step, attempt)
}

func validateBaselineChecks(contract contracts.Contract, report evidence.Report) error {
	expectedBaselinePass := true
	expectedFailures := make(map[string]bool)
	explicitPass := make(map[string]bool)
	for _, test := range contract.AcceptanceTests {
		if test.Baseline == "fail" {
			expectedBaselinePass = false
			expectedFailures[test.CommandID] = true
		} else if test.Baseline == "pass" {
			explicitPass[test.CommandID] = true
		}
	}
	for _, check := range report.Checks {
		failed := check.ExitCode != 0 || check.TimedOut || check.Truncated
		if failed == expectedFailures[check.ID] {
			continue
		}
		// Unimplemented baseline acceptance tests may fail Go compilation, causing go-vet
		// to exit non-zero alongside an expected go-test baseline failure.
		if check.ID == "go-vet" && expectedFailures["go-test"] && !explicitPass["go-vet"] &&
			failed && !check.TimedOut && !check.Truncated {
			continue
		}
		return fmt.Errorf("baseline check %s failed=%t; contract expected failed=%t", check.ID, failed, expectedFailures[check.ID])
	}
	if report.Passed != expectedBaselinePass {
		return fmt.Errorf("baseline result %t does not match contract expectation %t", report.Passed, expectedBaselinePass)
	}
	return nil
}

func compareProtectedTrees(controlRoot, candidateRoot string, paths config.ProtectedPaths) error {
	relative := append([]string(nil), paths.ProtectedFiles...)
	relative = append(relative, paths.ProtectedPrefixes...)
	for _, name := range relative {
		controlPath := filepath.Join(controlRoot, filepath.FromSlash(name))
		candidatePath := filepath.Join(candidateRoot, filepath.FromSlash(name))
		info, err := os.Stat(controlPath)
		if err != nil {
			if os.IsNotExist(err) {
				if _, candErr := os.Lstat(candidatePath); candErr == nil {
					return fmt.Errorf("candidate created protected path %s", name)
				} else if !os.IsNotExist(candErr) {
					return fmt.Errorf("candidate protected path %s: %w", name, candErr)
				}
				continue
			}
			return fmt.Errorf("trusted protected path %s: %w", name, err)
		}
		if info.IsDir() {
			if err := compareDirectories(controlPath, candidatePath, name); err != nil {
				return err
			}
			continue
		}
		candInfo, err := os.Lstat(candidatePath)
		if err != nil {
			return fmt.Errorf("candidate protected file %s: %w", name, err)
		}
		if candInfo.Mode()&os.ModeSymlink != 0 || candInfo.IsDir() {
			return fmt.Errorf("candidate protected file %s has unexpected file type", name)
		}
		controlHash, err := evidence.HashFile(controlPath)
		if err != nil {
			return err
		}
		candidateHash, err := evidence.HashFile(candidatePath)
		if err != nil {
			return fmt.Errorf("candidate protected file %s: %w", name, err)
		}
		if controlHash != candidateHash {
			return fmt.Errorf("candidate changed protected file %s", name)
		}
	}
	return nil
}

func compareDirectories(control, candidate, label string) error {
	controlHash, err := evidence.HashTree(control)
	if err != nil {
		return fmt.Errorf("hash trusted %s: %w", label, err)
	}
	candidateHash, err := evidence.HashTree(candidate)
	if err != nil {
		return fmt.Errorf("hash candidate %s: %w", label, err)
	}
	if controlHash != candidateHash {
		return fmt.Errorf("candidate changed protected directory %s", label)
	}
	return nil
}

func hashControlFile(root, name string) (string, error) {
	return evidence.HashFile(filepath.Join(root, name))
}

func hashPolicy(root string) (string, error) {
	var hashes []string
	entries, err := os.ReadDir(filepath.Join(root, "policy"))
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		hash, err := evidence.HashFile(filepath.Join(root, "policy", entry.Name()))
		if err != nil {
			return "", err
		}
		hashes = append(hashes, entry.Name()+":"+hash)
	}
	return evidence.HashBytes([]byte(strings.Join(hashes, "\n"))), nil
}

func renderStatePlan(checkpoint state.State) string {
	return fmt.Sprintf(`# Job plan

- Task: %s
- Job: %s
- Phase: %s
- Step: %d/%d
- Contract revision: %d
- Contract SHA-256: %s
- Candidate revision: %s
- Next action: %s

Structured state in state.json is authoritative.
`, checkpoint.TaskID, checkpoint.JobGUID, checkpoint.Phase, checkpoint.Step,
		checkpoint.TotalSteps, checkpoint.ContractRevision, checkpoint.ContractSHA256,
		checkpoint.CandidateRevision, checkpoint.NextAction)
}

func signalIssue(ctx context.Context, client gh.Client, checkpoint state.State, stateSHA, runURL, target string, contract *contracts.Contract) error {
	if checkpoint.IssueNumber < 1 {
		return nil
	}
	comment := renderStatusComment(checkpoint, stateSHA, runURL, contract)
	if err := client.UpsertStatusComment(ctx, checkpoint.IssueNumber, comment); err != nil {
		return fmt.Errorf("update issue status: %w", err)
	}
	if err := client.SwapPhaseLabel(ctx, checkpoint.IssueNumber, target); err != nil {
		return fmt.Errorf("signal %s: %w", target, err)
	}
	return nil
}

func renderStatusComment(checkpoint state.State, stateSHA, runURL string, contract *contracts.Contract) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Gossoon status\n\n- Phase: `%s`\n- Step: `%d/%d` (attempt `%d`)\n- State: `%s` @ `%s`\n- Candidate: `%s`\n",
		checkpoint.Phase, checkpoint.Step, checkpoint.TotalSteps, checkpoint.AttemptCount,
		checkpoint.StateBranch, stateSHA, checkpoint.CandidateBranch)
	if runURL != "" {
		fmt.Fprintf(&b, "- Run: %s\n", runURL)
	}
	fmt.Fprintf(&b, "- Next action: %s\n", checkpoint.NextAction)
	if checkpoint.Phase == state.AwaitingApproval && contract != nil {
		b.WriteString("\n### Contract steps\n\n")
		b.WriteString("```text\n")
		for _, step := range contract.Steps {
			fmt.Fprintf(&b, "Step %d: %s\n", step.ID, boundedInline(step.Summary))
		}
		b.WriteString("```\n\n### Acceptance test paths\n\n```text\n")
		for _, test := range contract.TestFiles {
			fmt.Fprintln(&b, test.Path)
		}
		b.WriteString("```\n")
	}
	const maxStatusBody = 30 << 10
	body := b.String()
	if len(body) <= maxStatusBody {
		return body
	}
	runes := []rune(body)
	for len([]byte(string(runes))) > maxStatusBody {
		runes = runes[:len(runes)-1024]
	}
	return string(runes) + "\n... truncated ...\n"
}

func boundedInline(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	value = strings.ReplaceAll(value, "`", "'")
	const limit = 1000
	if len(value) > limit {
		value = value[:limit] + "..."
	}
	return value
}
