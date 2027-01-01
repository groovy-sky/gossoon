package verification

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/evidence"
)

type Check struct {
	ID      string
	Program string
	Args    []string
}

func Registry() map[string]Check {
	return map[string]Check{
		"go-test": {
			ID:      "go-test",
			Program: "go",
			Args:    []string{"test", "-cover", "./..."},
		},
		"go-vet": {
			ID:      "go-vet",
			Program: "go",
			Args:    []string{"vet", "./..."},
		},
		"module-tidy-check": {
			ID:      "module-tidy-check",
			Program: "go",
			Args:    []string{"mod", "tidy", "-diff"},
		},
	}
}

func IDs() []string {
	registry := Registry()
	ids := make([]string, 0, len(registry))
	for id := range registry {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func Run(ctx context.Context, root, taskID string, step int, candidateRevision, contractHash string, checkIDs []string, maxOutput int, timeout time.Duration, logDir string) (evidence.Report, error) {
	registry := Registry()
	report := evidence.Report{
		SchemaVersion:     1,
		TaskID:            taskID,
		Step:              step,
		CandidateRevision: candidateRevision,
		ContractSHA256:    contractHash,
		Passed:            true,
	}
	for _, id := range checkIDs {
		check, ok := registry[id]
		if !ok {
			return report, fmt.Errorf("unknown trusted check %q", id)
		}
		result, err := runCheck(ctx, root, check, maxOutput, timeout, logDir)
		if err != nil {
			return report, err
		}
		report.Checks = append(report.Checks, result)
		if result.ExitCode != 0 || result.TimedOut || result.Truncated {
			report.Passed = false
		}
	}
	return report, nil
}

func runCheck(parent context.Context, root string, check Check, maxOutput int, timeout time.Duration, logDir string) (evidence.CheckResult, error) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, check.Program, check.Args...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	truncated := len(output) > maxOutput
	if truncated {
		output = output[:maxOutput]
	}
	result := evidence.CheckResult{
		ID:           check.ID,
		Command:      strings.Join(append([]string{check.Program}, check.Args...), " "),
		ExitCode:     0,
		TimedOut:     errors.Is(ctx.Err(), context.DeadlineExceeded),
		Truncated:    truncated,
		DurationMS:   time.Since(start).Milliseconds(),
		OutputSHA256: evidence.HashBytes(output),
	}
	if logDir != "" {
		if err := os.MkdirAll(logDir, 0o700); err != nil {
			return result, fmt.Errorf("create check log directory: %w", err)
		}
		logPath := filepath.Join(logDir, filepath.Base(check.ID)+".log")
		if err := os.WriteFile(logPath, output, 0o600); err != nil {
			return result, fmt.Errorf("write %s log: %w", check.ID, err)
		}
		result.OutputArtifact = "logs/" + filepath.Base(logPath)
	}
	if result.TimedOut {
		result.ExitCode = 124
	} else if err != nil {
		result.ExitCode = 1
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
		}
	}
	return result, nil
}
