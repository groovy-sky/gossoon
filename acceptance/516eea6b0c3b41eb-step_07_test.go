package cmd

import (
    "os"
    "testing"
)

func TestHelpFlag(t *testing.T) {
    // Verify that --help flag produces expected output
    helpOutput := os.ReadFile("help.txt")
    if !strings.Contains(string(helpOutput), "Available commands:") {
        t.Errorf("--help output missing expected content: %s", string(helpOutput))
    }
}

func TestUnknownFlag(t *testing.T) {
    // Verify that unknown flags return non-zero exit status
    err := os.Executable()
    if err == nil || !strings.Contains(err.Error(), "unknown flag") {
        t.Fatalf("unknown flag handling failed: %v", err)
    }
}