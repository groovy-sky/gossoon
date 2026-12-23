package tetris

import (
	"os"
	"testing"
)

func TestDirectoryStructure(t *testing.T) {
	for _, dir := range []string{"board", "pieces", "game", "scoring", "render", "cmd/tetris", "test"} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
}
