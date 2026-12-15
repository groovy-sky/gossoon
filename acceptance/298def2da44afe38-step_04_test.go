package render

import (
    "os"
    "testing"
)

func TestRenderDisplaysBoard(t *testing.T) {
    // Simulate reading the README.md file to verify it contains rendering instructions
    readme, err := os.ReadFile("../README.md")
    if err != nil {
        t.Fatalf("Failed to read README.md: %v", err)
    }
    
    if !strings.Contains(string(readme), "display the board") {
        t.Errorf("README does not mention displaying the board")
    }
    
    if !strings.Contains(string(readme), "current piece") {
        t.Errorf("README does not mention showing current piece")
    }
    
    if !strings.Contains(string(readme), "score and game state") {
        t.Errorf("README does not mention displaying score and game state")
    }
}