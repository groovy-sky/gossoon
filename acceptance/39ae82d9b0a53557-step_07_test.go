package tetris

import (
    "testing"
)

func TestREADMEExistsAndContainsControls(t *testing.T) {
    content, err := os.ReadFile("README.md")
    if err != nil {
        t.Fatalf("Failed to read README.md: %v", err)
    }
    
    if !strings.Contains(string(content), "Run the game with:") {
        t.Errorf("README does not contain 'Run the game with:'")
    }
    
    if !strings.Contains(string(content), "Left arrow") {
        t.Errorf("README does not mention left arrow control")
    }
    
    if !strings.Contains(string(content), "Right arrow") {
        t.Errorf("README does not mention right arrow control")
    }
    
    if !strings.Contains(string(content), "Up arrow") {
        t.Errorf("README does not mention up arrow control")
    }
    
    if !strings.Contains(string(content), "Down arrow") {
        t.Errorf("README does not mention down arrow control")
    }
    
    if !strings.Contains(string(content), "q") {
        t.Errorf("README does not mention 'q' to quit")
    }
}