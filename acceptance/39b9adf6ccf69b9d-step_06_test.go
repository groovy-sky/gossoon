package test

import (
	"fmt"
	"strings"
	"testing"
)

func TestCollisionBoundary(t *testing.T) {
	// Simulate a board with a block at the bottom-right corner
	board := make([][]bool, 20)
	for i := range board {
		board[i] = make([]bool, 10)
	}
	board[19][9] = true

	// Simulate a new tetromino trying to move right (should collide)
	tetromino := [4][2]int{{0, 0}, {0, 1}, {0, 2}, {0, 3}}
	newTetromino := [4][2]int{}
	for _, pos := range tetromino {
		newPos := [2]int{pos[0], pos[1] + 1}
		if newPos[1] >= 10 {
			t.Errorf("Collision detected at edge, but movement should be blocked")
		}
		newTetromino = append(newTetromino, newPos)
	}
}

func TestLineClearing(t *testing.T) {
	// Simulate a full line
	board := make([][]bool, 20)
	for i := range board {
		board[i] = make([]bool, 10)
	}
	for j := 0; j < 10; j++ {
		board[5][j] = true
	}

	// Clear the line and check if it's removed
	cleared := false
	for i, row := range board {
		if strings.Count(strings.Trim(fmt.Sprint(row), "[]"), "true") == 10 {
			cleared = true
			board = append(board[:i], board[i+1:]...)
		}
	}

	if !cleared {
		t.Errorf("Line clearing failed; line was not cleared")
	}
}
