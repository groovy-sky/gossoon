package cli

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCLIHelp(t *testing.T) {
	// Simulate CLI execution with --help flag
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}

	cmdPath := "../cmd/tetris"
	fullCmdPath := dir + "/" + cmdPath

	// Execute the CLI with --help flag
	path := fullCmdPath
	args := []string{"--help"}

	cmd := exec.Command(path, args...)
	output, err := cmd.CombinedOutput()

	if err != nil {
		t.Fatalf("CLI execution failed: %v", err)
	}

	got := string(output)
	if !strings.Contains(got, "Usage:") {
		t.Errorf("Expected 'Usage:' in output, got: %q", got)
	}

	if !strings.Contains(got, "--help") {
		t.Errorf("Expected '--help' flag description in output, got: %q", got)
	}
}

func TestCLIInvalidFlags(t *testing.T) {
	// Simulate CLI execution with invalid flags
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current directory: %v", err)
	}

	cmdPath := "../cmd/tetris"
	fullCmdPath := dir + "/" + cmdPath

	// Execute the CLI with invalid flag
	path := fullCmdPath
	args := []string{"--invalid-flag"}

	cmd := exec.Command(path, args...)
	output, err := cmd.CombinedOutput()

	if err == nil {
		t.Fatalf("Expected error for invalid flag, but none occurred")
	}

	got := string(output)
	if !strings.Contains(got, "Unknown flag: --invalid-flag") {
		t.Errorf("Expected 'Unknown flag: --invalid-flag' in output, got: %q", got)
	}
}
