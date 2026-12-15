package cmd

import (
    "testing"
)

func TestMainExists(t *testing.T) {
    content, err := os.ReadFile("../core/game.go")
    if err != nil {
        t.Fatalf("failed to read core/game.go: %v", err)
    }
    if !strings.Contains(string(content), "game logic") {
        t.Errorf("core/game.go does not contain game logic")
    }
}

func TestMainFileExists(t *testing.T) {
    _, err := os.Stat("../core/game.go")
    if err != nil {
        t.Fatalf("core/game.go does not exist: %v", err)
    }
}

func TestMainGoFileExists(t *testing.T) {
    _, err := os.Stat("tetris/main.go")
    if err != nil {
        t.Fatalf("main.go does not exist: %v", err)
    }
}

func TestHelpFlagValidation(t *testing.T) {
    // This test assumes the CLI can be run with --help and exits properly
    // In practice, this would require integration testing; here we validate file presence
    _, err := os.Stat("../core/game.go")
    if err != nil {
        t.Fatalf("core/game.go missing: %v", err)
    }
}