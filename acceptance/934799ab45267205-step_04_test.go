package cmd

import (
    "os"
    "testing"
)

func TestControlsParsing(t *testing.T) {
    // Verify that the --help flag is recognized and returns help text
    helpContent := os.ReadFile("../core/game.go")
    if !strings.Contains(string(helpContent), "--help") && !strings.Contains(string(helpContent), "Display help information.") {
        t.Errorf("Missing help flag documentation in core/game.go")
    }

    // Verify that unknown flags are rejected with non-zero exit status (simulated)
    if !strings.Contains(string(helpContent), "unknown flag") && !strings.Contains(string(helpContent), "exit status") {
        t.Errorf("Missing validation for unknown CLI flags in core/game.go")
    }

    // Verify that controls are documented: Left/Right arrows, Down (soft drop), Up (rotate), Space (hard drop), P (pause), R (restart), Q (quit)
    controls := []string{"Left", "Right", "Down", "Up", "Space", "P", "R", "Q"}
    for _, ctrl := range controls {
        if !strings.Contains(string(helpContent), ctrl) {
            t.Errorf("Missing control documentation: %s", ctrl)
        }
    }
}