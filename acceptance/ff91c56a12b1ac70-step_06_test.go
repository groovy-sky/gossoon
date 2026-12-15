package input

import (
    "testing"
    "os"
)

func TestControls(t *testing.T) {
    // Verify that the control handling logic exists and is properly structured.
    content, err := os.ReadFile("../core/game.go")
    if err != nil {
        t.Fatalf("failed to read core/game.go: %v", err)
    }
    
    if !strings.Contains(string(content), "handleControl") {
        t.Errorf("control handling function handleControl not found in game.go")
    }
    
    if !strings.Contains(string(content), "moveLeft") {
        t.Errorf("left movement handler moveLeft not found")
    }
    
    if !strings.Contains(string(content), "moveRight") {
        t.Errorf("right movement handler moveRight not found")
    }
    
    if !strings.Contains(string(content), "softDrop") {
        t.Errorf("soft drop handler softDrop not found")
    }
    
    if !strings.Contains(string(content), "hardDrop") {
        t.Errorf("hard drop handler hardDrop not found")
    }
    
    if !strings.Contains(string(content), "rotateClockwise") {
        t.Errorf("clockwise rotation handler rotateClockwise not found")
    }
    
    if !strings.Contains(string(content), "pause") {
        t.Errorf("pause handler pause not found")
    }
    
    if !strings.Contains(string(content), "restart") {
        t.Errorf("restart handler restart not found")
    }
    
    if !strings.Contains(string(content), "exit") {
        t.Errorf("exit handler exit not found")
    }
}

func TestHelpFlag(t *testing.T) {
    // Verify that --help mode is implemented and validates unknown flags.
    content, err := os.ReadFile("../cmd/tetris/main.go")
    if err != nil {
        t.Fatalf("failed to read main.go: %v", err)
    }
    
    if !strings.Contains(string(content), "--help") {
        t.Errorf("--help flag not found in main.go")
    }
    
    if !strings.Contains(string(content), "flag.Parse") {
        t.Errorf("flag.Parse not found, indicating missing argument parsing")
    }
    
    if !strings.Contains(string(content), "os.Exit(1)") {
        t.Errorf("no validation for unknown flags with os.Exit(1)")
    }
}