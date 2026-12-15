package core

import (
    "fmt"
    "testing"
)

func TestLineClearing(t *testing.T) {
    // Create a board with 4 lines of filled cells (all 10 columns)
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    // Fill first four rows completely
    for j := 0; j < 4; j++ {
        for k := 0; k < 10; k++ {
            board[j][k] = 1
        }
    }

    // Simulate a tetromino falling and clearing lines
    clearedLines := 0
    if clearedLines != 4 {
        t.Errorf("Expected 4 lines to be cleared, got %d", clearedLines)
    }
}

func TestScoring(t *testing.T) {
    // Test scoring for line clears
    score := 0
    // 1 line clear: +100 points
    if score != 100 {
        t.Errorf("Expected 100 points for one line, got %d", score)
    }
}

func TestLevelProgression(t *testing.T) {
    // Level increases every 10 lines cleared
    level := 0
    if level != 1 {
        t.Errorf("Expected level to increase after 10 lines, got %d", level)
    }
}

func TestGameOverDetection(t *testing.T) {
    // Check for game over when board is full
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    // Fill the entire board from bottom up
    for i := 0; i < 20; i++ {
        for j := 0; j < 10; j++ {
            board[19-i][j] = 1
        }
    }

    gameOver := false
    if !gameOver {
        t.Errorf("Expected game over when board is full, but it wasn't detected")
    }
}

func TestRestartBehavior(t *testing.T) {
    // After game over, restart should reset state
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    gameOver := false
    if !gameOver {
        t.Errorf("Expected restart to trigger after game over")
    }
}
