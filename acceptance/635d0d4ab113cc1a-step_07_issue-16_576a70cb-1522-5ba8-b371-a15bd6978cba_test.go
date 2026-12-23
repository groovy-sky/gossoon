package main

import (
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
