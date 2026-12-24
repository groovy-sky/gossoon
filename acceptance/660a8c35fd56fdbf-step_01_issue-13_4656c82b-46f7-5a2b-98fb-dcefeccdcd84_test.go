package tetris

import (
	"os"
	"strings"
	"testing"
)

func TestDirectoryStructure(t *testing.T) {
	for _, dir := range []string{"board", "pieces", "game", "scoring", "render", "cmd/tetris"} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
	data1, err1 := os.ReadFile("README.md")
	if err1 != nil {
		t.Fatalf("read %q: %v", "README.md", err1)
	}
	for _, want := range []string{"Tetris Game", "go run ./workspace/tetris/cmd/tetris"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
