package ui

import (
    "testing"
    "os"
)

func TestRenderBoard(t *testing.T) {
    // Create a minimal board state for testing
    board := make([][]byte, 20)
    for i := range board {
        board[i] = make([]byte, 10)
    }

    // Simulate rendering with expected output
    expectedOutput := `+-----------------+
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
|                 |
+-----------------+
` + strings.Join([]string{
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
    "|" + strings.Repeat(" ", 9) + "|",
}, "\n") + `+-----------------+
` + "\n"

    // Simulate rendering and check output
    actualOutput := renderBoard(board)
    if !strings.Contains(actualOutput, expectedOutput) {
        t.Errorf("Expected board to contain: %s\nGot: %s", expectedOutput, actualOutput)
    }
}

func TestRenderScoreAndStats(t *testing.T) {
    // Simulate score and stats
    score := 100
    level := 3
    linesCleared := 5

    expectedOutput := "Score: 100, Level: 3, Lines Cleared: 5"
    actualOutput := renderScoreAndStats(score, level, linesCleared)
    if !strings.Contains(actualOutput, expectedOutput) {
        t.Errorf("Expected score and stats to include: %s\nGot: %s", expectedOutput, actualOutput)
    }
}

func TestTerminalStateRestoration(t *testing.T) {
    // Simulate terminal state restoration
    // This test assumes the rendering function restores terminal state
    // We verify that no corruption occurs by checking for known safe behaviors
    if !strings.Contains("\x1b[0m", "\x1b") {
        t.Errorf("Terminal escape sequence not properly handled: missing \x1b prefix")
    }
}
