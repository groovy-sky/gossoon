package gamestate

import (
    "testing"
)

// TestClearLines verifies that lines are correctly cleared and score/level updated.
func TestClearLines(t *testing.T) {
    // Create a new game state
    gs := NewGameState()

    // Fill row 19 (bottom row) to simulate a completed line
    for j := 0; j < 10; j++ {
        gs.Board[19][j] = 1
    }

    // Clear lines and verify score and level updates
    gs.ClearLines()
    
    // Check that the bottom row is cleared (row 19 should be empty)
    if len(gs.Board[19]) != 0 || gs.Board[19][0] != 0 {
        t.Errorf("Expected row 19 to be cleared, but found block at position %d", gs.Board[19][0])
    }

    // Check that score increased by 100 points (for one line)
    if gs.Score != 100 {
        t.Errorf("Expected score to increase by 100, but got %d", gs.Score)
    }

    // Check that level is updated correctly (level = (lines/10) + 1)
    if gs.Level != 2 {
        t.Errorf("Expected level to be 2 after clearing one line, but got %d", gs.Level)
    }
}

// TestCheckGameOver verifies game over condition when board is full.
func TestCheckGameOver(t *testing.T) {
    // Create a new game state
    gs := NewGameState()

    // Fill the top row (row 0) with blocks to trigger game over
    for j := 0; j < 10; j++ {
        gs.Board[0][j] = 1
    }

    // Check if game is over
    gs.CheckGameOver()

    // Verify GameOver flag is set
    if !GameOver {
        t.Errorf("Expected GameOver to be true when top row is full, but it was false")
    }
}

// TestUpdateScore verifies that score increases correctly based on lines cleared.
func TestUpdateScore(t *testing.T) {
    // Create a new game state
    gs := NewGameState()

    // Update score for 2 lines cleared
    gs.UpdateScore(2)

    // Verify score increased by 300 points (for two lines)
    if gs.Score != 300 {
        t.Errorf("Expected score to increase by 300, but got %d", gs.Score)
    }
}