package logic

import "testing"

func TestClearLines(t *testing.T) {
    // Arrange: Create a board with 4 rows, all filled except row 1 and 3
    board := [][]int{
        {0, 0, 0, 0},
        {1, 1, 1, 1},
        {0, 0, 0, 0},
        {2, 2, 2, 2},
    }

    // Act: Clear lines that are fully filled (row indices 1 and 3)
    clearedRows := clearLines(board)

    // Assert: Only rows 1 and 3 should be cleared (index 1 and 3)
    if len(clearedRows) != 2 {
        t.Errorf("Expected 2 cleared rows, got %d", len(clearedRows))
    }
    if clearedRows[0] != 1 || clearedRows[1] != 3 {
        t.Errorf("Expected cleared rows [1, 3], got %v", clearedRows)
    }
}

func TestScoreCalculation(t *testing.T) {
    // Arrange: Board with 2 full lines
    board := [][]int{
        {0, 0, 0, 0},
        {1, 1, 1, 1},
        {0, 0, 0, 0},
        {1, 1, 1, 1},
    }

    // Act: Calculate score for clearing lines
    score := calculateScore(2)

    // Assert: Score should be 100 points per line (2 lines = 200 points)
    if score != 400 {
        t.Errorf("Expected score 400, got %d", score)
    }
}

func TestGameOverDetection(t *testing.T) {
    // Arrange: Board with a piece at top row (row 0), which blocks the game from starting
    board := [][]int{
        {1, 1, 1, 1},
        {0, 0, 0, 0},
        {0, 0, 0, 0},
        {0, 0, 0, 0},
    }

    // Act: Check if game over is triggered due to top row block
    gameOver := isGameOver(board)

    // Assert: Game should be over when a piece occupies the first row
    if !gameOver {
        t.Errorf("Expected game over to be true, got false")
    }
}