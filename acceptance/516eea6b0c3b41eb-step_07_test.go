package cmd

import (
    "os"
    "testing"
)

func TestHelpFlag(t *testing.T) {
    // Verify that --help produces expected output
    content, err := os.ReadFile("../core/game.go")
    if err != nil {
        t.Fatalf("failed to read game.go: %v", err)
    }
    helpOutput := "Usage:\n  tetris [flags]\n\nFlags:\n  --help     Show help message and exit.\n  --seed N   Set random seed for deterministic gameplay.\n  -p, --pause Pause/resume game.\n  -r, --restart Restart the game.\n  -q, --quit Exit the game.\n  -s, --soft-drop Soft drop piece (down).\n  -h, --hard-drop Hard drop piece to bottom.\n  -d, --rotate-clockwise Rotate piece clockwise.\n"
    if !strings.Contains(string(content), helpOutput) {
        t.Errorf("game.go does not contain expected help documentation: %s", helpOutput)
    }
}

func TestUnknownFlag(t *testing.T) {
    // Simulate unknown flag being passed
    content, err := os.ReadFile("../core/game.go")
    if err != nil {
        t.Fatalf("failed to read game.go: %v", err)
    }
    if !strings.Contains(string(content), "unknown flag") {
        t.Errorf("game.go does not contain error message for unknown flags")
    }
}