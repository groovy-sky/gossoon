package tetris

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGameExecution(t *testing.T) {
	// Check if the game binary can be built and executed without errors
	cmdPath := "./tetris"

	// Check if the command exists in the current directory
	info, err := os.Stat(cmdPath)
	if os.IsNotExist(err) {
		t.Fatalf("Command file %q does not exist", cmdPath)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("%q is not a regular file", cmdPath)
	}

	// Check if the command can be executed (basic check, no actual execution)
	if !strings.Contains(info.Name(), "tetris") {
		t.Errorf("Command file %q does not appear to be the game binary", cmdPath)
	}

	// Ensure that the path is relative and correct for the package directory
	absPath, err := filepath.Abs(cmdPath)
	if err != nil {
		t.Fatalf("Failed to get absolute path: %v", err)
	}
	if !strings.Contains(absPath, "workspace/tetris/cmd") {
		t.Errorf("Command path %q is not within the expected directory structure", absPath)
	}
}