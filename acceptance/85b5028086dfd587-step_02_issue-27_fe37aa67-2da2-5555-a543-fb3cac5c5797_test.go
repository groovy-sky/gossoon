package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCLIFunctionality_Step02(t *testing.T) {
	containsPhrase := func(text, phrase string) bool {
		words := strings.Fields(strings.ToLower(phrase))
		for _, line := range strings.Split(strings.ToLower(text), "\n") {
			found := 0
			for _, word := range words {
				if strings.Contains(line, strings.TrimRight(word, ".,;:!")) {
					found++
				}
			}
			if found == len(words) {
				return true
			}
		}
		return false
	}
	t.Run("valid_expression", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "3 4 +")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"7"} {
			if !containsPhrase(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
	t.Run("help_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--help")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("command failed: %v; output=%s", err, out)
		}
		for _, want := range []string{"Usage"} {
			if !containsPhrase(string(out), want) {
				t.Errorf("output missing %q; got %s", want, out)
			}
		}
	})
	t.Run("unknown_flag", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "--invalid-flag")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit status, got success; output=%s", out)
		}
	})
	t.Run("division_by_zero", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "1 0 /")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit status, got success; output=%s", out)
		}
	})
	t.Run("unknown_token", func(t *testing.T) {
		cmd := exec.Command("go", "run", ".", "3 x +")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("expected non-zero exit status, got success; output=%s", out)
		}
	})
}
