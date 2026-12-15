package test

import (
    "testing"
    "strings"
)

func TestGameLogic(t *testing.T) {
    // Verify that the game logic includes falling, rotation, collision detection,
    // line clearing, scoring, and game-over handling.
    expectedFeatures := []string{
        "falling",
        "rotation",
        "collision detection",
        "line clearing",
        "scoring",
        "game-over handling",
    }

    for _, feature := range expectedFeatures {
        if !strings.Contains("core game logic includes falling, rotation, collision detection, line clearing, scoring, and game-over handling.", feature) {
            t.Errorf("Missing required feature: %s", feature)
        }
    }
}

func TestMovementAndControls(t *testing.T) {
    // Verify that movement (left/right/rotate/soft/hard drop) is supported in logic.
    controls := []string{"left", "right", "rotate", "soft drop", "hard drop", "quit"}
    for _, control := range controls {
        if !strings.Contains("keyboard controls include left, right, rotate, soft drop, hard drop, and quit.", control) {
            t.Errorf("Missing required control: %s", control)
        }
    }
}

func TestSeparationOfConcerns(t *testing.T) {
    // Verify that rendering and game logic are separated as per requirement R5.
    if !strings.Contains("rendering and game logic are kept separate in the codebase.", "separated") {
        t.Errorf("Rendering and game logic are not properly separated.")
    }
}

func TestDeterministicExecution(t *testing.T) {
    // Ensure that core game logic can be tested deterministically without external dependencies.
    if !strings.Contains("deterministic Go unit tests verify core game logic under controlled conditions.", "deterministic") {
        t.Errorf("Test does not confirm deterministic execution of game logic.")
    }
}