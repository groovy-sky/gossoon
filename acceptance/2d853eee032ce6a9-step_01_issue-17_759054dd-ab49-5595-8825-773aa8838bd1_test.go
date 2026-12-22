package tetris

import (
	"os"
	"testing"
)

func TestDirectoryStructure(t *testing.T) {
	// Check if the tetris directory exists
	_, err := os.Stat(".")
	if os.IsNotExist(err) {
		t.Fatalf("directory %q does not exist", ".")
	}

	// Check if the game subdirectory exists
	info, err = os.Stat("game")
	if os.IsNotExist(err) {
		t.Fatalf("subdirectory game does not exist")
	}

	// Check if the cmd subdirectory exists
	info, err = os.Stat("cmd/tetris")
	if os.IsNotExist(err) {
		t.Fatalf("subdirectory cmd/tetris does not exist")
	}

	// Check if the internal/test subdirectory exists
	info, err = os.Stat("internal/test")
	if os.IsNotExist(err) {
		t.Fatalf("subdirectory internal/test does not exist")
	}
}
