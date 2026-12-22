package tetris

import (
	"exec"

	"strings"
	"testing"
)

func TestCLIFlags(t *testing.T) {
	// Test --help flag
	cmd := exec.Command("go", "run", "./workspace/tetris/cmd/tetris", "--help")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Failed to run --help: %v\nOutput: %s", err, output)
	}

	if !strings.Contains(string(output), "Usage:") {
		t.Errorf("--help output does not contain 'Usage:'\nGot: %s", output)
	}
}

func TestInvalidFlags(t *testing.T) {
	// Test unknown flag
	cmd := exec.Command("go", "run", "./workspace/tetris/cmd/tetris", "--invalid")
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("Expected error for --invalid flag, but got none\nOutput: %s", output)
	}

	if !strings.Contains(string(output), "Unknown flag:") {
		t.Errorf("Error message does not contain 'Unknown flag:'\nGot: %s", output)
	}
}

func TestANSIRendering(t *testing.T) {
	// This test would typically involve checking the rendered board in an ANSI terminal,
	// but for simplicity, we'll just verify that the CLI runs without errors.
	cmd := exec.Command("go", "run", "./workspace/tetris/cmd/tetris")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("CLI failed to run: %v\nOutput: %s", err, output)
	}

	// Check for basic ANSI escape sequences in the output
	if !strings.Contains(string(output), "\x1b[") {
		t.Errorf("No ANSI escape sequences found in output\nGot: %s", output)
	}
}
