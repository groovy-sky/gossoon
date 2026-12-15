//go:build !ignore

package tetris

import "testing"

func TestInitializeStructure(t *testing.T) {
    // Verify that the required directory structure exists and is correctly initialized
    expectedDirs := []string{"game", "input", "render", "logic", "cmd"}
    for _, dir := range expectedDirs {
        if _, err := os.Stat(dir); os.IsNotExist(err) {
            t.Errorf("Missing required directory: %s", dir)
        }
    }

    // Verify that main package is present (indicated by existence of main.go)
    if _, err := os.Stat("main.go"); os.IsNotExist(err) {
        t.Fatalf("Main entry point missing: main.go")
    }

    // Verify game logic and rendering components are initialized
    if _, err := os.Stat("game/game.go"); os.IsNotExist(err) {
        t.Errorf("Game logic file missing: game/game.go")
    }
    
    if _, err := os.Stat("render/render.go"); os.IsNotExist(err) {
        t.Errorf("Rendering component missing: render/render.go")
    }

    // Verify that core components are structured correctly
    expectedFiles := []string{"game/game.go", "input/input.go", "render/render.go", "logic/logic.go", "cmd/tetris/main.go"}
    for _, file := range expectedFiles {
        if _, err := os.Stat(file); os.IsNotExist(err) {
            t.Errorf("Missing required component: %s", file)
        }
    }
}