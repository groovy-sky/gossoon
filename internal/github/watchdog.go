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
		pending := checkpoint.PendingDispatch
		if pending == nil {
			continue
		}
		runs, err := c.FindWorkflowRun(ctx, pending.IdempotencyKey)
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
			if err := checkpoint.Advance("block", "", state.Limits{MaxCycles: ^int(0) >> 1, MaxAttemptsPerStep: ^int(0) >> 1, MaxContractRevisions: ^int(0) >> 1}, now); err != nil {
				return results, fmt.Errorf("%s: block state: %w", branch, err)
			}
			checkpoint.PendingDispatch = nil
			checkpoint.NextAction = "operator inspection required"
			encoded, err := json.MarshalIndent(checkpoint, "", "  ")
			if err != nil {
				return results, err
			}
			if _, err := c.CommitFiles(ctx, branch, ref.Object.SHA, "gossoon: block stale handoff", []File{{Path: "state.json", Content: append(encoded, '\n')}}); err != nil {
				return results, err
			}
			results = append(results, WatchdogResult{Branch: branch, Action: "blocked", Reason: "dispatch retry limit exhausted"})
			continue
		}
		if !options.Apply {
			results = append(results, WatchdogResult{Branch: branch, Action: "would-redispatch", Reason: "stale handoff"})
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
		if err := c.Dispatch(ctx, pending.Target, checkpoint.TaskID, checkpoint.JobGUID, newSHA, pending.IdempotencyKey); err != nil {
			return results, fmt.Errorf("%s: dispatch recovery: %w", branch, err)
		}
		results = append(results, WatchdogResult{Branch: branch, Action: "redispatched", Reason: pending.Target})
	}
	return results, nil
}
