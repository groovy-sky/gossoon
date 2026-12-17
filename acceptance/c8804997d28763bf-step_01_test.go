package tetris

import (
	"os"
	"testing"
)

func TestDirectoryStructure(t *testing.T) {
	// Check if the tetris directory exists
	info, err := os.Stat("tetris")
	if os.IsNotExist(err) {
		t.Fatalf("directory 'tetris' does not exist")
	}
	if !info.IsDir() {
		t.Fatalf("'tetris' is not a directory")
	}

	// Check if the required subdirectories exist
	subdirs := []string{"game", "render", "input", "cli", "test", "random", "cmd"}
	for _, subdir := range subdirs {
		info, err := os.Stat("tetris/" + subdir)
		if os.IsNotExist(err) {
			t.Fatalf("subdirectory 'tetris/%s' does not exist", subdir)
		}
		if !info.IsDir() {
			t.Fatalf("'tetris/%s' is not a directory", subdir)
		}
	}

	// Check if the cmd/tetris file exists
	info, err = os.Stat("tetris/cmd/tetris")
	if os.IsNotExist(err) {
		t.Fatalf("file 'tetris/cmd/tetris' does not exist")
	}
}
