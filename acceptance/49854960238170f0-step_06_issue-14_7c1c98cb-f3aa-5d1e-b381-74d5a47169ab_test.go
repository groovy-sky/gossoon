package render

import (
	"strings"
	"testing"
)

func TestRenderingBasics(t *testing.T) {
	r := NewRenderer()
	if err := r.ClearScreen(); err != nil {
		t.Fatalf("ClearScreen failed: %v", err)
	}
	if err := r.RestoreTerminal(); err != nil {
		t.Fatalf("RestoreTerminal failed: %v", err)
	}
	if err := r.SaveTerminal(); err != nil {
		t.Fatalf("SaveTerminal failed: %v", err)
	}
}

func TestANSIOutput(t *testing.T) {
	r := NewRenderer()
	text := "Tetris Game"
	if output := r.RenderText(text); !strings.Contains(output, text) {
		t.Fatalf("RenderText missing expected text: %s", output)
	}
	if output := r.RenderBoard([][]int{{1, 0}, {1, 1}}); !strings.Contains(output, "██") {
		t.Fatalf("RenderBoard did not produce ANSI blocks")
	}
}
