package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCLIFlags(t *testing.T) {
	t.Run("help_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Usage:", "Start the Tetris game", "Flags:"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
	t.Run("unknown_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--invalid")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit status, got success; output=%s", out)
		}
	})
}

func TestCLIRendering(t *testing.T) {
	data1, err1 := os.ReadFile("README.md")
	if err1 != nil {
		t.Fatalf("read %q: %v", "README.md", err1)
	}
	for _, want := range []string{"ANSI terminal rendering", "terminal state restoration"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
