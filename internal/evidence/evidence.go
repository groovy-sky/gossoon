package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

type Report struct {
	SchemaVersion     int           `json:"schema_version"`
	TaskID            string        `json:"task_id"`
	Step              int           `json:"step"`
	CandidateRevision string        `json:"candidate_revision"`
	ContractSHA256    string        `json:"contract_sha256"`
	Checks            []CheckResult `json:"checks"`
	Passed            bool          `json:"passed"`
}

type CheckResult struct {
	ID             string `json:"id"`
	Command        string `json:"command"`
	ExitCode       int    `json:"exit_code"`
	TimedOut       bool   `json:"timed_out"`
	Truncated      bool   `json:"truncated"`
	DurationMS     int64  `json:"duration_ms,omitempty"`
	OutputSHA256   string `json:"output_sha256,omitempty"`
	OutputArtifact string `json:"output_artifact,omitempty"`
}

func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func HashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return HashBytes(data), nil
}

func HashTree(root string) (string, error) {
	var entries []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		relative = filepath.ToSlash(relative)
		if relative == ".git" && entry.IsDir() {
			return filepath.SkipDir
		}
		if filepath.IsAbs(relative) {
			return fmt.Errorf("absolute path escaped tree root")
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("tree contains symlink %s", relative)
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		entries = append(entries, fmt.Sprintf("%s\x00%x\n", relative, sha256.Sum256(data)))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("hash candidate tree: %w", err)
	}
	sort.Strings(entries)
	return HashBytes([]byte(entriesToString(entries))), nil
}

func entriesToString(entries []string) string {
	var result []byte
	for _, entry := range entries {
		result = append(result, entry...)
	}
	return string(result)
}

func Validate(report Report, candidateRevision, contractHash string, expectedChecks []string) error {
	if report.SchemaVersion != 1 {
		return fmt.Errorf("unsupported evidence schema %d", report.SchemaVersion)
	}
	if report.CandidateRevision != candidateRevision {
		return fmt.Errorf("evidence candidate %q does not match %q", report.CandidateRevision, candidateRevision)
	}
	if report.ContractSHA256 != contractHash {
		return fmt.Errorf("evidence contract hash does not match frozen contract")
	}
	seen := make(map[string]bool, len(report.Checks))
	calculatedPassed := true
	for _, check := range report.Checks {
		if seen[check.ID] {
			return fmt.Errorf("evidence contains duplicate check %q", check.ID)
		}
		seen[check.ID] = true
		if check.ExitCode != 0 || check.TimedOut || check.Truncated {
			calculatedPassed = false
		}
	}
	if report.Passed != calculatedPassed {
		return fmt.Errorf("evidence passed flag %t does not match check results %t", report.Passed, calculatedPassed)
	}
	for _, expected := range expectedChecks {
		if !seen[expected] {
			return fmt.Errorf("evidence is missing expected check %q", expected)
		}
	}
	return nil
}
