package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCLIFlags(t *testing.T) {
	t.Run("help", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Usage:", "Available flags"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
	t.Run("invalid_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--unknown")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit status, got success; output=%s", out)
		}
	})
	t.Run("pause_control", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "-p")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Paused"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
	t.Run("restart_control", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "-r")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Restarting game"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
}
