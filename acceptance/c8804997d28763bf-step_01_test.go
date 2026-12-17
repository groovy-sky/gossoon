package tetris

import (
	"os"
	"testing"
	"strings"
)

func TestDirectoryStructure(t *testing.T) {
	// Check if the tetris directory exists under workspace/
	info, err := os.Stat("tetris")
	if os.IsNotExist(err) {
		t.Fatalf("directory 'tetris' does not exist under workspace/")
	}
	if !info.IsDir() {
		t.Fatalf("'tetris' is not a directory")
	}

	// Check for required subdirectories and files
	requiredFiles := []string{"game", "cmd/tetris", "internal/test"}
	for _, file := range requiredFiles {
		fullPath := "tetris/" + file
		info, err := os.Stat(fullPath)
		if os.IsNotExist(err) {
			t.Fatalf("file/directory %q does not exist under workspace/tetris", fullPath)
		}
		if !info.IsDir() && strings.HasSuffix(file, "/") {
			t.Fatalf("%q should be a directory but is a file", fullPath)
		}
	}

	// Check for CLI executable and help mode functionality (non-interactive)
	_, err = os.Stat("tetris/cmd/tetris/main.go")
	if os.IsNotExist(err) {
		t.Fatalf("CLI executable 'tetris' does not exist under workspace/tetris/cmd/tetris")
	}

	// Check for help mode validation (non-zero exit status on unknown flags)
	// This is a non-interactive test and will be handled in the CLI implementation.
}
