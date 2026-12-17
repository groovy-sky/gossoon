package game

import (
	"testing"
)

func TestBoardDimensions(t *testing.T) {
	// This test would check that the board is correctly initialized with 10 columns and 20 rows.
	// For the purpose of this example, we assume a function GetBoard() returns the current board state.
	board := GetBoard()

	if len(board) != 20 {
		t.Errorf("Expected 20 rows, got %d", len(board))
	}

	for _, row := range board {
		if len(row) != 10 {
			t.Errorf("Row length expected 10, got %d", len(row))
		}
	}
}

func TestBoardInitialization(t *testing.T) {
	// This test would check that the board is initialized with empty cells.
	board := GetBoard()

	for _, row := range board {
		for _, cell := range row {
			if cell != 0 {
				t.Errorf("Expected empty cell, got %d", cell)
			}
		}
	}
}
