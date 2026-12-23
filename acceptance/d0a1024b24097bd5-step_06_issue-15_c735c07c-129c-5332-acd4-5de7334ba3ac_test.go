package main

import (
	"os"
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
		for _, want := range []string{"Usage:", "tetris [flags]"} {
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
}

func TestCLIInterface(t *testing.T) {
	data1, err1 := os.ReadFile("tetris.go")
	if err1 != nil {
		t.Fatalf("read %q: %v", "tetris.go", err1)
	}
	for _, want := range []string{"func main()", "flag.Parse()", "os.Exit(0)"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "tetris.go", want)
		}
	}
}
