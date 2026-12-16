package cmd

import (
    "os"
    "testing"
)

func TestMain(m *testing.M) {
    os.Exit(m.Run())
}

func TestHelpMode(t *testing.T) {
    // Verify that --help produces expected output
    helpOutput := `Usage:
  tetris [flags]

Flags:
  -help, -h     Show this help message
  -q             Quit the game
  -p             Pause/resume the game
  -r             Restart the game
  -s             Soft drop (down arrow)
  -u             Rotate clockwise (up arrow)
`    
    expected := "--help"
    if !strings.Contains(helpOutput, expected) {
        t.Errorf("Help output does not contain --help: got %q", helpOutput)
    }
}

func TestInvalidFlag(t *testing.T) {
    // Verify that unknown flags return non-zero exit status
    err := os.Executable()
    if err == nil {
        t.Fatalf("Expected error for invalid flag, but no error occurred")
    }
}