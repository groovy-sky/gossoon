package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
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
	DraftPath        string
	EvidencePath     string
	SourceSHA        string
	JobGUID          string
	RuntimeDigest    string
	ModelDigest      string
	ControllerDigest string
	Repository       string
	IssueNumber      int
	RunURL           string
	AutoStart        bool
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
	if options.DraftPath == "" {
		return "", fmt.Errorf("planner draft is required")
	}
	var draft contracts.Draft
	if err := config.DecodeFile(options.DraftPath, &draft); err != nil {
		return "", err
	}
	if err := draft.Validate(task, assets.Limits.MaxPlanSteps); err != nil {
		return "", err
	}
	if err := contracts.ValidateDraftContract(draft, contract); err != nil {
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
		return "", fmt.Errorf("job_guid %q does not match derived GUID %q", options.JobGUID, derivedJobGUID)
	}
	report, err := readEvidence(options.EvidencePath)
	if err != nil {
		return "", err
	}
	if report.TaskID != task.TaskID || report.Step != 0 {
		return "", fmt.Errorf("baseline evidence does not bind task %q step 0", task.TaskID)
	}
	contractHash, err := evidence.HashFile(options.ContractPath)
	if err != nil {
		return "", err
	}
	if err := evidence.Validate(report, report.CandidateRevision, contractHash, activationChecks(contract)); err != nil {
		return "", err
	}
	if report.CandidateRevision != "main-"+options.SourceSHA && report.CandidateRevision != options.SourceSHA {
		return "", fmt.Errorf("baseline evidence candidate %q is not source revision", report.CandidateRevision)
	}
	if err := validateMeasuredBaseline(report); err != nil {
		return "", err
	}
	if options.IssueNumber > 0 {
		issue, err := client.GetIssue(ctx, options.IssueNumber)
		if err != nil {
			return "", err
		}
		if issue.State != "open" {
			return "", fmt.Errorf("source issue %d is closed", options.IssueNumber)
		}
	}
	mainRef, err := client.Ref(ctx, "main")
	if err != nil {
		return "", err
	}
	if mainRef.Object.SHA != options.SourceSHA {
		return "", fmt.Errorf("main moved after planning: expected %q, found %q", options.SourceSHA, mainRef.Object.SHA)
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
	plannerTestPrompt, err := hashControlFile(options.Root, "prompts/planner-test.txt")
	if err != nil {
		return "", err
	}
	doerPrompt, err := hashControlFile(options.Root, "prompts/doer.txt")
	if err != nil {
		return "", err
	}
	doerProfile, err := hashControlFile(options.Root, "profiles/executor.json")
	if err != nil {
		return "", err
	}
	checkpoint.Provenance = map[string]string{
		"planner_prompt":      checkpoint.PromptRevision,
		"planner_test_prompt": plannerTestPrompt,
		"doer_prompt":         doerPrompt,
		"planner_profile":     checkpoint.ProfileRevision,
		"doer_profile":        doerProfile,
		"model_image":         options.ModelDigest,
		"runtime_image":       options.RuntimeDigest,
		"controller_image":    options.ControllerDigest,
		"task_file_sha256":    evidence.HashBytes(originalTaskData),
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	if err := checkpoint.Advance("plan_ready", "evidence/baseline.json", limits, time.Now()); err != nil {
		return "", err
	}
	checkpoint.NextAction = "await maintainer approval"
	initialLabel := "gossoon:awaiting-approval"
	if options.AutoStart {
		if err := checkpoint.Advance("approve", "", limits, time.Now()); err != nil {
			return "", err
		}
		checkpoint.NextAction = fmt.Sprintf("implement step 1 of %d", checkpoint.TotalSteps)
		initialLabel = "gossoon:step-1"
	}
	if err := checkpoint.Validate(); err != nil {
		return "", err
	}
	candidateRef, err := client.Ref(ctx, checkpoint.CandidateBranch)
	switch {
	case err == nil && candidateRef.Object.SHA != options.SourceSHA:
		return "", fmt.Errorf("candidate branch already exists at %q", candidateRef.Object.SHA)
	case err == nil:
		// A prior run may have created the branch before state persistence failed.
	case !gh.IsNotFound(err):
		return "", fmt.Errorf("read candidate branch: %w", err)
	default:
		if err := client.CreateBranch(ctx, checkpoint.CandidateBranch, options.SourceSHA); err != nil {
			return "", fmt.Errorf("create candidate branch: %w", err)
		}
	}
	contractData, err := os.ReadFile(options.ContractPath)
	if err != nil {
		return "", err
	}
	taskData, err := os.ReadFile(options.TaskPath)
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
	files := append([]gh.File{
		{Path: "requirements.json", Content: taskData},
		{Path: "task-source.json", Content: originalTaskData},
		{Path: "contract.json", Content: contractData},
		{Path: "PLAN.md", Content: []byte(renderStatePlan(*checkpoint))},
		{Path: "state.json", Content: append(stateData, '\n')},
		{Path: "evidence/baseline.json", Content: evidenceData},
	}, acceptanceFiles(contract)...)
	draftData, err := os.ReadFile(options.DraftPath)
	if err != nil {
		return "", err
	}
	files = append(files, gh.File{Path: "draft.json", Content: draftData})
	commitSHA, err := client.CreateOrphanBranch(ctx, checkpoint.StateBranch,
		"gossoon: freeze contract for "+task.TaskID, files)
	if err != nil {
		return "", err
	}
	if checkpoint.IssueNumber > 0 {
		if err := signalIssue(ctx, client, *checkpoint, commitSHA, options.RunURL,
			initialLabel, &contract); err != nil {
			return "", err
		}
	}
	return commitSHA, nil
}

type PersistWorkOptions struct {
	ControlRoot      string
	CandidateRoot    string
	JobGUID          string
	ExpectedStateSHA string
	ProposalPath     string
	EvidencePath     string
	Actor            string
	RunURL           string
	Step             int
}

func PersistWork(ctx context.Context, client gh.Client, options PersistWorkOptions) (string, error) {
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
	if checkpoint.JobGUID != options.JobGUID {
		return "", fmt.Errorf("state job_guid %q does not match %q", checkpoint.JobGUID, options.JobGUID)
	}
	if options.Step < 0 || (options.Step > 0 && options.Step > checkpoint.TotalSteps) {
		return "", fmt.Errorf("invalid step %d for total_steps %d", options.Step, checkpoint.TotalSteps)
	}
	if options.Step == 0 {
		if checkpoint.Phase != state.AwaitingApproval {
			return "", fmt.Errorf("state %s is not awaiting maintainer approval", checkpoint.Phase)
		}
	} else {
		if options.Step != checkpoint.Step+1 {
			return "", fmt.Errorf("expected next step %d, got %d", checkpoint.Step+1, options.Step)
		}
		validPhase := checkpoint.Phase == state.Implementing || (options.Step == 1 && checkpoint.Phase == state.AwaitingApproval)
		if !validPhase {
			return "", fmt.Errorf("state %s cannot persist step %d", checkpoint.Phase, options.Step)
		}
	}
	mainRef, err := client.Ref(ctx, "main")
	if err != nil {
		return "", err
	}
	if mainRef.Object.SHA != checkpoint.SourceRevision {
		return "", fmt.Errorf("main moved after approval: expected %q, found %q",
			checkpoint.SourceRevision, mainRef.Object.SHA)
	}
	if checkpoint.IssueNumber > 0 {
		issue, err := client.GetIssue(ctx, checkpoint.IssueNumber)
		if err != nil {
			return "", err
		}
		if issue.State != "open" {
			return "", fmt.Errorf("source issue %d is closed", checkpoint.IssueNumber)
		}
	}
	taskData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "requirements.json")
	if err != nil {
		return "", err
	}
	contractData, err := client.FileAtRef(ctx, options.ExpectedStateSHA, "contract.json")
	if err != nil {
		return "", err
	}
	var task contracts.Task
	if err := config.Decode(taskData, &task); err != nil {
		return "", err
	}
	if err := task.Validate(); err != nil {
		return "", err
	}
	var contract contracts.Contract
	if err := config.Decode(contractData, &contract); err != nil {
		return "", err
	}
	knownChecks := map[string]struct{}{}
	for _, id := range activationChecks(contract) {
		knownChecks[id] = struct{}{}
	}
	if err := contract.Validate(task, knownChecks); err != nil {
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
		return "", fmt.Errorf("proposal status %q is not ready", proposal.Status)
	}
	if err := validateStepProposal(proposal, contract, options.Step, checkpoint.CandidateRevision, options.CandidateRoot); err != nil {
		return "", err
	}
	report, err := readEvidence(options.EvidencePath)
	if err != nil {
		return "", err
	}
	if report.TaskID != task.TaskID || report.Step != options.Step {
		return "", fmt.Errorf("verification evidence does not bind task %q step %d", task.TaskID, options.Step)
	}
	treeHash, err := evidence.HashTree(options.CandidateRoot)
	if err != nil {
		return "", err
	}
	if err := evidence.Validate(report, treeHash, contractHash, activationChecks(contract)); err != nil {
		return "", err
	}
	if !report.Passed {
		return "", fmt.Errorf("verification did not pass")
	}
	if err := compareProtectedTrees(options.ControlRoot, options.CandidateRoot, assets.Protected); err != nil {
		return "", err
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
		content, err := os.ReadFile(filepath.Join(options.CandidateRoot, filepath.FromSlash(edit.FilePath)))
		if err != nil {
			return "", fmt.Errorf("read applied edit %s: %w", edit.FilePath, err)
		}
		files = append(files, gh.File{Path: edit.FilePath, Content: content})
	}
	isFinalStep := options.Step == 0 || options.Step == checkpoint.TotalSteps
	candidateCommitMsg := "gossoon: complete " + checkpoint.TaskID
	if !isFinalStep {
		candidateCommitMsg = fmt.Sprintf("gossoon: complete step %d/%d for %s", options.Step, checkpoint.TotalSteps, checkpoint.TaskID)
	}
	candidateSHA, err := client.CommitFiles(ctx, checkpoint.CandidateBranch, checkpoint.CandidateRevision,
		candidateCommitMsg, files)
	if err != nil {
		return "", err
	}
	limits := state.Limits{
		MaxCycles:            assets.Limits.MaxCycles,
		MaxAttemptsPerStep:   assets.Limits.MaxAttemptsPerStep,
		MaxContractRevisions: assets.Limits.MaxContractRevisions,
	}
	now := time.Now()
	if checkpoint.Phase == state.AwaitingApproval {
		if err := checkpoint.Advance("approve", "", limits, now); err != nil {
			return "", err
		}
		if len(checkpoint.History) > 0 {
			checkpoint.History[len(checkpoint.History)-1].Actor = options.Actor
		}
	}
	proposalArtifactPath := "proposals/final.json"
	evidenceArtifactPath := "evidence/final.json"
	stateCommitMsg := "gossoon: persist completed work"
	if isFinalStep {
		if err := checkpoint.Advance("verification_ready", evidenceArtifactPath, limits, now); err != nil {
			return "", err
		}
		if err := checkpoint.Advance("checks_passed", evidenceArtifactPath, limits, now); err != nil {
			return "", err
		}
		checkpoint.Step = checkpoint.TotalSteps
		checkpoint.NextAction = "human review and merge the pull request"
	} else {
		proposalArtifactPath = fmt.Sprintf("proposals/step-%02d.json", options.Step)
		evidenceArtifactPath = fmt.Sprintf("evidence/step-%02d.json", options.Step)
		stateCommitMsg = fmt.Sprintf("gossoon: persist step %d/%d", options.Step, checkpoint.TotalSteps)
		if err := checkpoint.Advance("step_passed", evidenceArtifactPath, limits, now); err != nil {
			return "", err
		}
		checkpoint.Step = options.Step
		checkpoint.NextAction = fmt.Sprintf("implement step %d of %d", options.Step+1, checkpoint.TotalSteps)
	}
	checkpoint.AttemptCount = 1
	checkpoint.CandidateRevision = candidateSHA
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
	stateSHA, err := client.CommitFiles(ctx, stateBranch, options.ExpectedStateSHA,
		stateCommitMsg, []gh.File{
			{Path: "state.json", Content: append(updatedState, '\n')},
			{Path: "PLAN.md", Content: []byte(renderStatePlan(checkpoint))},
			{Path: proposalArtifactPath, Content: proposalData},
			{Path: evidenceArtifactPath, Content: evidenceData},
		})
	if err != nil {
		return "", err
	}
	if checkpoint.IssueNumber > 0 {
		if isFinalStep {
			_, err := client.CreatePullRequest(ctx, checkpoint.CandidateBranch,
				"Gossoon: complete "+checkpoint.TaskID,
				fmt.Sprintf("Closes #%d\n\nAutomated implementation for `%s`.", checkpoint.IssueNumber, checkpoint.TaskID))
			if err != nil {
				return "", fmt.Errorf("create completion pull request: %w", err)
			}
			if err := signalIssue(ctx, client, checkpoint, stateSHA, options.RunURL, "gossoon:done", &contract); err != nil {
				return "", err
			}
		} else {
			nextLabel := fmt.Sprintf("gossoon:step-%d", options.Step+1)
			if err := signalIssue(ctx, client, checkpoint, stateSHA, options.RunURL, nextLabel, &contract); err != nil {
				return "", err
			}
		}
	}
	return stateSHA, nil
}

func validateFinalProposal(proposal contracts.DoerResult, contract contracts.Contract,
	baseRevision, candidateRoot string) error {
	return validateStepProposal(proposal, contract, 0, baseRevision, candidateRoot)
}

func validateStepProposal(proposal contracts.DoerResult, contract contracts.Contract,
	step int, baseRevision, candidateRoot string) error {
	if !sameSet(proposal.CheckIDs, activationChecks(contract)) {
		return fmt.Errorf("proposal checks do not match the frozen contract")
	}
	allowed := map[string]bool{}
	if step > 0 && step <= len(contract.Steps) {
		for _, editable := range contract.Steps[step-1].EditablePaths {
			allowed[editable] = true
		}
	} else {
		for _, s := range contract.Steps {
			for _, editable := range s.EditablePaths {
				allowed[editable] = true
			}
		}
	}
	frozen := map[string]bool{}
	for _, test := range contract.TestFiles {
		frozen[test.Path] = true
	}
	seen := map[string]bool{}
	for _, edit := range proposal.Edits {
		if seen[edit.FilePath] {
			return fmt.Errorf("proposal edits %q more than once", edit.FilePath)
		}
		seen[edit.FilePath] = true
		clean := path.Clean(edit.FilePath)
		if clean != edit.FilePath || !strings.HasPrefix(clean, "workspace/") {
			return fmt.Errorf("proposal path %q is unsafe", edit.FilePath)
		}
		if frozen[clean] {
			return fmt.Errorf("proposal attempts to edit frozen acceptance test %q", clean)
		}
		underAllowedPath := false
		for root := range allowed {
			if clean == root || strings.HasPrefix(clean, strings.TrimSuffix(root, "/")+"/") {
				underAllowedPath = true
				break
			}
		}
		if !underAllowedPath {
			return fmt.Errorf("proposal path %q is outside contract editable paths", clean)
		}
		if edit.BaseRevision != baseRevision {
			return fmt.Errorf("proposal base %q differs from candidate %q", edit.BaseRevision, baseRevision)
		}
		if len(edit.Replacements) != 1 {
			return fmt.Errorf("proposal path %q must contain one whole-file replacement", clean)
		}
		content, err := os.ReadFile(filepath.Join(candidateRoot, filepath.FromSlash(clean)))
		if err != nil {
			return fmt.Errorf("read applied proposal path %q: %w", clean, err)
		}
		if string(content) != edit.Replacements[0].New {
			return fmt.Errorf("applied proposal path %q differs from declared replacement", clean)
		}
	}
	return nil
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	values := make(map[string]bool, len(a))
	for _, value := range a {
		values[value] = true
	}
	for _, value := range b {
		if !values[value] {
			return false
		}
	}
	return true
}

func readEvidence(path string) (evidence.Report, error) {
	var report evidence.Report
	if err := config.DecodeFile(path, &report); err != nil {
		return report, err
	}
	return report, nil
}

func validateMeasuredBaseline(report evidence.Report) error {
	goTestFailed := false
	for _, check := range report.Checks {
		if check.TimedOut || check.Truncated {
			return fmt.Errorf("baseline check %s timed out or was truncated", check.ID)
		}
		switch check.ID {
		case "go-test":
			goTestFailed = check.ExitCode != 0
		case "module-tidy-check":
			if check.ExitCode != 0 {
				return fmt.Errorf("baseline module-tidy-check unexpectedly failed")
			}
		}
	}
	if !goTestFailed {
		return fmt.Errorf("baseline go-test must fail before an implementation is approved")
	}
	return nil
}

func acceptanceFiles(contract contracts.Contract) []gh.File {
	files := make([]gh.File, 0, len(contract.TestFiles))
	for _, test := range contract.TestFiles {
		files = append(files, gh.File{
			Path:    "acceptance/" + evidence.HashBytes([]byte(test.Path))[:16] + "-" + filepath.Base(test.Path),
			Content: []byte(test.Content),
		})
	}
	return files
}

func activationChecks(contract contracts.Contract) []string {
	seen := map[string]bool{}
	for _, test := range contract.AcceptanceTests {
		seen[test.CommandID] = true
	}
	for _, step := range contract.Steps {
		for _, id := range step.CheckIDs {
			seen[id] = true
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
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
	entries, err := os.ReadDir(filepath.Join(root, "policy"))
	if err != nil {
		return "", err
	}
	hashes := make([]string, 0, len(entries))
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
		b.WriteString("\n### Contract steps\n\n```text\n")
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
