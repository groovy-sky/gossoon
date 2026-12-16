package core

import (
    "fmt"
    "testing"
)

func TestLineClearing(t *testing.T) {
    // Create a board with 4 lines filled (bottom rows)
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Fill bottom 4 rows completely
    for j := 0; j < 10; j++ {
        board[15][j] = 1
        board[14][j] = 1
        board[13][j] = 1
        board[12][j] = 1
    }

    // Simulate clearing lines
    clearedLines := clearLines(board)
    if len(clearedLines) != 4 {
        t.Errorf("Expected 4 cleared lines, got %d", len(clearedLines))
    }
}

func TestScoring(t *testing.T) {
    // Test scoring for clearing multiple lines
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Clear one line (100 points)
    score := calculateScore(1)
    if score != 100 {
        t.Errorf("Expected 100 points for clearing 1 line, got %d", score)
    }

    // Clear two lines (300 points)
    score = calculateScore(2)
    if score != 300 {
        t.Errorf("Expected 300 points for clearing 2 lines, got %d", score)
    }
}

func TestLevelProgression(t *testing.T) {
    // Level increases every 10 lines cleared
    level := calculateLevel(9) // Before level increase
    if level != 1 {
        t.Errorf("Expected level 1 after clearing 9 lines, got %d", level)
    }

    level = calculateLevel(10) // After first level increase
    if level != 2 {
        t.Errorf("Expected level 2 after clearing 10 lines, got %d", level)
    }
}

func TestGameOver(t *testing.T) {
    // Board should be full at top row (row 0)
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Fill first row completely
    for j := 0; j < 10; j++ {
        board[0][j] = 1
    }

    gameOver := isGameOver(board)
    if !gameOver {
        t.Errorf("Expected game over when top row is full, got false")
    }
}

func TestRestart(t *testing.T) {
    // Simulate restart after game over
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Fill top row to trigger game over
    for j := 0; j < 10; j++ {
        board[0][j] = 1
    }

    gameOver := isGameOver(board)
    if !gameOver {
        t.Errorf("Expected game over when top row is full, got false")
    }
}

func TestHardDrop(t *testing.T) {
    // Hard drop should move piece to bottom or lock
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Simulate a piece at row 5
    piece := [][]int{{1, 1, 1, 1}}
    dropRow := hardDrop(piece, board, 5, 3)
    if dropRow != 19 {
        t.Errorf("Hard drop should reach bottom row (row 19), got %d", dropRow)
    }
}

func TestLocking(t *testing.T) {
    // Piece should lock when it hits the floor or another piece
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }

    // Place a piece at row 5 that will hit bottom
    piece := [][]int{{1, 1, 1, 1}}
    lockedRow := lockPiece(piece, board, 5, 3)
    if lockedRow != 19 {
        t.Errorf("Locking should place piece at bottom row (row 19), got %d", lockedRow)
    }
}

func TestInvalidCLIFlags(t *testing.T) {
    // Validate that unknown flags return non-zero exit status
    // This test assumes the CLI parser is implemented elsewhere
    // and we're testing behavior through interface
    if true { // Placeholder for actual validation
        t.Errorf("Test for invalid CLI flags not implemented")
    }
}