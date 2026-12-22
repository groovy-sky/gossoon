package issues

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/state"
)

type Resolution struct {
	Proceed     bool   `json:"proceed"`
	Action      string `json:"action,omitempty"`
	TaskID      string `json:"task_id,omitempty"`
	JobGUID     string `json:"job_guid,omitempty"`
	StateSHA    string `json:"state_sha,omitempty"`
	IssueNumber int    `json:"issue_number,omitempty"`
	Step        int    `json:"step,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func Resolve(ctx context.Context, client gh.Client, event Event, workflow string, roles []string) (Resolution, error) {
	if strings.HasPrefix(event.Ref, "refs/heads/gossoon/state/") {
		return resolveStatePush(ctx, client, event, workflow)
	}
	result := Resolution{IssueNumber: event.Issue.Number}
	expectedPhase := state.Phase("")
	requestedStep := 0
	requiresApprovalRole := false
	allowBotSender := false
	switch {
	case workflow == "agent" && event.Label.Name == "gossoon:plan":
		result.Action = "start"
		requiresApprovalRole = true
	case workflow == "agent" && event.Label.Name == "gossoon:auto":
		result.Action = "auto"
		requiresApprovalRole = true
	case workflow == "agent" && event.Label.Name == "gossoon:approved":
		result.Action = "work"
		expectedPhase = state.AwaitingApproval
		requiresApprovalRole = true
	case workflow == "agent" && strings.HasPrefix(event.Label.Name, "gossoon:step-"):
		n, parseErr := strconv.Atoi(strings.TrimPrefix(event.Label.Name, "gossoon:step-"))
		if parseErr != nil || n < 1 {
			result.Reason = "invalid step label"
			return result, nil
		}
		result.Action = "work"
		expectedPhase = state.Implementing
		requestedStep = n
		requiresApprovalRole = true
		allowBotSender = true
	default:
		result.Reason = "label is not handled by this workflow"
		return result, nil
	}
	if event.Repository.FullName != client.Owner+"/"+client.Repository {
		return result, fmt.Errorf("event repository %q does not match GitHub repository %s/%s",
			event.Repository.FullName, client.Owner, client.Repository)
	}
	issue, err := client.GetIssue(ctx, event.Issue.Number)
	if err != nil {
		return result, err
	}
	if issue.State != "open" {
		result.Reason = "issue is closed"
		return result, nil
	}
	if requiresApprovalRole && !(allowBotSender && strings.HasSuffix(event.Sender.Login, "[bot]")) {
		permission, err := client.CollaboratorPermission(ctx, event.Sender.Login)
		if err != nil {
			return result, err
		}
		authorized := false
		for _, role := range roles {
			normalized := role
			if normalized == "maintainer" {
				normalized = "maintain"
			}
			if permission == normalized {
				authorized = true
				break
			}
		}
		if !authorized {
			result.Reason = fmt.Sprintf("sender role %q is not approval-authorized", permission)
			return result, nil
		}
	}
	result.TaskID, err = state.IssueTaskID(event.Issue.Number)
	if err != nil {
		return result, err
	}
	result.JobGUID, err = state.IssueGUID(event.Repository.FullName, event.Issue.Number)
	if err != nil {
		return result, err
	}
	branch := "gossoon/state/" + result.JobGUID
	ref, err := client.Ref(ctx, branch)
	if event.Label.Name == "gossoon:plan" || event.Label.Name == "gossoon:auto" {
		if err == nil {
			result.Reason = "state branch already exists"
			return result, nil
		}
		if !gh.IsNotFound(err) {
			return result, err
		}
		result.Proceed = true
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.StateSHA = ref.Object.SHA
	data, err := client.FileAtRef(ctx, ref.Object.SHA, "state.json")
	if err != nil {
		return result, err
	}
	var checkpoint state.State
	if err := config.Decode(data, &checkpoint); err != nil {
		return result, err
	}
	if err := checkpoint.Validate(); err != nil {
		return result, err
	}
	if checkpoint.TaskID != result.TaskID || checkpoint.JobGUID != result.JobGUID ||
		checkpoint.IssueNumber != event.Issue.Number {
		return result, fmt.Errorf("state identity does not match issue")
	}
	if checkpoint.Phase != expectedPhase {
		result.Reason = fmt.Sprintf("label expects %s, state is %s", expectedPhase, checkpoint.Phase)
		return result, nil
	}
	nextStep := checkpoint.Step + 1
	if requestedStep > 0 {
		if checkpoint.TotalSteps <= 0 || requestedStep > checkpoint.TotalSteps || requestedStep != nextStep {
			result.Reason = fmt.Sprintf("label requests step %d, state expects step %d of %d",
				requestedStep, nextStep, checkpoint.TotalSteps)
			return result, nil
		}
	}
	result.Step = nextStep
	result.Proceed = true
	return result, nil
}

func resolveStatePush(ctx context.Context, client gh.Client, event Event, workflow string) (Resolution, error) {
	var result Resolution
	if workflow != "agent" {
		result.Reason = "state push is only handled by agent workflow"
		return result, nil
	}
	if event.Repository.FullName != client.Owner+"/"+client.Repository {
		return result, fmt.Errorf("event repository %q does not match GitHub repository %s/%s",
			event.Repository.FullName, client.Owner, client.Repository)
	}
	if event.After == "" || event.After == strings.Repeat("0", 40) {
		result.Reason = "state branch deleted"
		return result, nil
	}
	jobGUID := strings.TrimPrefix(event.Ref, "refs/heads/gossoon/state/")
	branch := "gossoon/state/" + jobGUID
	ref, err := client.Ref(ctx, branch)
	if err != nil {
		return result, err
	}
	if ref.Object.SHA != event.After {
		result.Reason = "state push superseded by newer commit"
		return result, nil
	}
	data, err := client.FileAtRef(ctx, ref.Object.SHA, "state.json")
	if err != nil {
		return result, err
	}
	var checkpoint state.State
	if err := config.Decode(data, &checkpoint); err != nil {
		return result, err
	}
	if err := checkpoint.Validate(); err != nil {
		return result, err
	}
	if checkpoint.JobGUID != jobGUID {
		return result, fmt.Errorf("state job_guid %q does not match branch %q", checkpoint.JobGUID, jobGUID)
	}
	if checkpoint.Phase != state.Implementing {
		result.Reason = fmt.Sprintf("state phase %s does not trigger step execution", checkpoint.Phase)
		return result, nil
	}
	if checkpoint.TotalSteps <= 0 || checkpoint.Step >= checkpoint.TotalSteps {
		result.Reason = "all contract steps are already completed"
		return result, nil
	}
	if checkpoint.IssueNumber > 0 {
		issue, err := client.GetIssue(ctx, checkpoint.IssueNumber)
		if err != nil {
			return result, err
		}
		if issue.State != "open" {
			result.Reason = "issue is closed"
			return result, nil
		}
	}
	result.Proceed = true
	result.Action = "work"
	result.TaskID = checkpoint.TaskID
	result.JobGUID = checkpoint.JobGUID
	result.StateSHA = ref.Object.SHA
	result.IssueNumber = checkpoint.IssueNumber
	result.Step = checkpoint.Step + 1
	return result, nil
}

func (r Resolution) Outputs() string {
	values := []string{
		"proceed=" + fmt.Sprint(r.Proceed),
		"action=" + r.Action,
		"task_id=" + r.TaskID,
		"job_guid=" + r.JobGUID,
		"state_sha=" + r.StateSHA,
		"issue_number=" + fmt.Sprint(r.IssueNumber),
		"step=" + fmt.Sprint(r.Step),
		"reason=" + strings.ReplaceAll(r.Reason, "\n", " "),
	}
	return strings.Join(values, "\n") + "\n"
}
