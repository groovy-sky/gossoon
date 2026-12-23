package tetris

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestDirectoryStructure(t *testing.T) {
	for _, dir := range []string{"game", "cmd/tetris", "internal/test"} {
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
	for _, want := range []string{"Tetris game implementation"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
	data2, err2 := os.ReadFile("cmd/tetris/main.go")
	if err2 != nil {
		t.Fatalf("read %q: %v", "cmd/tetris/main.go", err2)
	}
	for _, want := range []string{"func main()"} {
		if !strings.Contains(string(data2), want) {
			t.Errorf("%q missing expected text %q", "cmd/tetris/main.go", want)
		}
	}
}

func TestCLIHelp(t *testing.T) {
	t.Run("help_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Usage:", "Flags:"} {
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
