package tetris

import (
	"os"
	"strings"
	"testing"
)

func TestFlagValidation(t *testing.T) {
	// Test unknown flag

	out, err := os.ReadFile("../../internal/test/flag_validation_output.txt")
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	expected := "unknown flag: -x\n"
	if !strings.Contains(string(out), expected) {
		t.Errorf("got %q, want substring %q", string(out), expected)
	}

	// Test --help flag
	cmd = "./tetris --help"
	out, err = os.ReadFile("../../internal/test/help_output.txt")
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	expected = "usage: tetris [flags]\n\nFlags:\n\t--help\tshow help\n"
	if !strings.Contains(string(out), expected) {
		t.Errorf("got %q, want substring %q", string(out), expected)
	}

	// Test valid flag combination
	cmd = "./tetris --help -v"
	out, err = os.ReadFile("../../internal/test/valid_flags_output.txt")
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	expected = "unknown flag: -v\n"
	if !strings.Contains(string(out), expected) {
		t.Errorf("got %q, want substring %q", string(out), expected)
	}
}
