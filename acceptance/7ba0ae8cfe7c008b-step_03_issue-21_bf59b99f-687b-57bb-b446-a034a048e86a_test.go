package tetris

import (
	"os"
	"strings"
	"testing"
)

func TestRenderingLayout_Step03(t *testing.T) {
	for _, dir := range []string{"core"} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
	data1, err1 := os.ReadFile("core/game.go")
	if err1 != nil {
		t.Fatalf("read %q: %v", "core/game.go", err1)
	}
	for _, want := range []string{"type Board struct", "func (b *Board) Render"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "core/game.go", want)
		}
	}
	data2, err2 := os.ReadFile("README.md")
	if err2 != nil {
		t.Fatalf("read %q: %v", "README.md", err2)
	}
	for _, want := range []string{"ANSI escape codes", "terminal state restoration"} {
		if !strings.Contains(string(data2), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
