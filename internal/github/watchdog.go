package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/state"
)

type WatchdogOptions struct {
	StaleAfter    time.Duration
	MaxDispatches int
	Apply         bool
	RunURL        string
}

type WatchdogResult struct {
	Branch string `json:"branch"`
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func (c Client) ReconcileWatchdog(ctx context.Context, options WatchdogOptions, now time.Time) ([]WatchdogResult, error) {
	refs, err := c.StateBranches(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]WatchdogResult, 0, len(refs))
	for _, ref := range refs {
		branch := strings.TrimPrefix(ref.Ref, "refs/heads/")
		data, err := c.FileAtRef(ctx, ref.Object.SHA, "state.json")
		if err != nil {
			return results, fmt.Errorf("%s: read state: %w", branch, err)
		}
		var checkpoint state.State
		if err := config.Decode(data, &checkpoint); err != nil {
			return results, fmt.Errorf("%s: %w", branch, err)
		}
		if err := checkpoint.Validate(); err != nil {
			return results, fmt.Errorf("%s: %w", branch, err)
		}
		if checkpoint.IssueNumber == 0 || checkpoint.Phase == state.Complete || checkpoint.Phase == state.Blocked {
			continue
		}
		issue, err := c.GetIssue(ctx, checkpoint.IssueNumber)
		if err != nil {
			return results, fmt.Errorf("%s: read issue: %w", branch, err)
		}
		if issue.State != "open" {
			if options.Apply {
				newSHA, err := c.blockWatchdogJob(ctx, branch, ref.Object.SHA, &checkpoint,
					"issue is closed", now)
				if err != nil {
					return results, err
				}
				if err := c.finishWatchdogSignal(ctx, checkpoint, newSHA, "gossoon:blocked", options.RunURL); err != nil {
					return results, err
				}
			}
			action := "would-block"
			if options.Apply {
				action = "blocked"
			}
			results = append(results, WatchdogResult{Branch: branch, Action: action, Reason: "issue is closed"})
			continue
		}
		pending := checkpoint.PendingDispatch
		if pending == nil {
			continue
		}
		runs, err := c.FindIssueWorkflowRun(ctx, checkpoint.IssueNumber, pending.Target)
		if err != nil {
			return results, fmt.Errorf("%s: list workflow runs: %w", branch, err)
		}
		active := false
		for _, run := range runs {
			if run.Status == "queued" || run.Status == "in_progress" || run.Status == "waiting" {
				active = true
				break
			}
		}
		if active {
			results = append(results, WatchdogResult{Branch: branch, Action: "leave", Reason: "active workflow run"})
			continue
		}
		timestamp, err := time.Parse(time.RFC3339, pending.Timestamp)
		if err != nil {
			return results, fmt.Errorf("%s: invalid pending timestamp: %w", branch, err)
		}
		if now.Sub(timestamp) < options.StaleAfter {
			results = append(results, WatchdogResult{Branch: branch, Action: "leave", Reason: "handoff is not stale"})
			continue
		}
		if pending.DispatchAttempts >= options.MaxDispatches {
			if !options.Apply {
				results = append(results, WatchdogResult{Branch: branch, Action: "would-block", Reason: "dispatch retry limit exhausted"})
				continue
			}
			newSHA, err := c.blockWatchdogJob(ctx, branch, ref.Object.SHA, &checkpoint,
				"handoff retry limit exhausted", now)
			if err != nil {
				return results, err
			}
			if err := c.finishWatchdogSignal(ctx, checkpoint, newSHA, "gossoon:blocked", options.RunURL); err != nil {
				return results, err
			}
			results = append(results, WatchdogResult{Branch: branch, Action: "blocked", Reason: "handoff retry limit exhausted"})
			continue
		}
		if !options.Apply {
			results = append(results, WatchdogResult{Branch: branch, Action: "would-resignal", Reason: "stale handoff"})
			continue
		}
		pending.DispatchAttempts++
		pending.Timestamp = now.UTC().Format(time.RFC3339)
		encoded, err := json.MarshalIndent(checkpoint, "", "  ")
		if err != nil {
			return results, err
		}
		newSHA, err := c.CommitFiles(ctx, branch, ref.Object.SHA, "gossoon: claim watchdog retry", []File{{Path: "state.json", Content: append(encoded, '\n')}})
		if err != nil {
			return results, err
		}
		pending.ExpectedStateSHA = newSHA
		if err := c.finishWatchdogSignal(ctx, checkpoint, newSHA, pending.Target, options.RunURL); err != nil {
			return results, fmt.Errorf("%s: label recovery: %w", branch, err)
		}
		results = append(results, WatchdogResult{Branch: branch, Action: "resignaled", Reason: pending.Target})
	}
	return results, nil
}

func (c Client) blockWatchdogJob(ctx context.Context, branch, expectedSHA string, checkpoint *state.State, reason string, now time.Time) (string, error) {
	limits := state.Limits{
		MaxCycles:            ^int(0) >> 1,
		MaxAttemptsPerStep:   ^int(0) >> 1,
		MaxContractRevisions: ^int(0) >> 1,
	}
	if err := checkpoint.Advance("block", reason, limits, now); err != nil {
		return "", fmt.Errorf("%s: block state: %w", branch, err)
	}
	checkpoint.PendingDispatch = nil
	checkpoint.NextAction = "operator inspection required"
	encoded, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return "", err
	}
	newSHA, err := c.CommitFiles(ctx, branch, expectedSHA, "gossoon: block stale job",
		[]File{{Path: "state.json", Content: append(encoded, '\n')}})
	if err != nil {
		return "", err
	}
	return newSHA, nil
}

func (c Client) finishWatchdogSignal(ctx context.Context, checkpoint state.State, stateSHA, target, runURL string) error {
	body := fmt.Sprintf("## Gossoon status\n\n- Phase: `%s`\n- Step: `%d/%d` (attempt `%d`)\n- State: `%s` @ `%s`\n- Candidate: `%s`\n- Next action: %s\n",
		checkpoint.Phase, checkpoint.Step, checkpoint.TotalSteps, checkpoint.AttemptCount,
		checkpoint.StateBranch, stateSHA, checkpoint.CandidateBranch, checkpoint.NextAction)
	if runURL != "" {
		body = strings.Replace(body, "- Next action:", "- Run: "+runURL+"\n- Next action:", 1)
	}
	if err := c.UpsertStatusComment(ctx, checkpoint.IssueNumber, body); err != nil {
		return err
	}
	return c.SwapPhaseLabel(ctx, checkpoint.IssueNumber, target)
}
