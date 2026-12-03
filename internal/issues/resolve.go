package issues

import (
	"context"
	"fmt"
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
	Reason      string `json:"reason,omitempty"`
}

func Resolve(ctx context.Context, client gh.Client, event Event, workflow string, roles []string) (Resolution, error) {
	result := Resolution{IssueNumber: event.Issue.Number}
	expectedPhase := state.Phase("")
	requiresApprovalRole := false
	switch workflow + ":" + event.Label.Name {
	case "planner:gossoon:plan":
		result.Action = "start"
		requiresApprovalRole = true
	case "planner:gossoon:approved":
		result.Action = "approve"
		expectedPhase = state.AwaitingApproval
		requiresApprovalRole = true
	case "planner:gossoon:review":
		result.Action = "evaluate"
		expectedPhase = state.DispatchPlanner
	case "doer:gossoon:do":
		result.Action = "do"
		expectedPhase = state.DispatchDoer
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
	if requiresApprovalRole {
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
	if event.Label.Name == "gossoon:plan" {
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
	result.Proceed = true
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
		"reason=" + strings.ReplaceAll(r.Reason, "\n", " "),
	}
	return strings.Join(values, "\n") + "\n"
}
