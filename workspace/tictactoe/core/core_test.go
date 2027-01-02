package core

import (
	"testing"
)

func TestBoard_ValidateMove(t *testing.T) {
	b := NewBoard()

	t.Run("Valid move", func(t *testing.T) {
		if err := b.ValidateMove(1); err != nil {
			t.Errorf("Expected valid move, got error: %v", err)
		}
	})

	t.Run("Out of range low", func(t *testing.T) {
		if err := b.ValidateMove(0); err == nil {
			t.Error("Expected error for position 0, got nil")
		}
	})

	t.Run("Out of range high", func(t *testing.T) {
		if err := b.ValidateMove(10); err == nil {
			t.Error("Expected error for position 10, got nil")
		}
	})

	t.Run("Occupied cell", func(t *testing.T) {
		_ = b.MakeMove(5, PlayerX)
		if err := b.ValidateMove(5); err == nil {
			t.Error("Expected error for occupied position 5, got nil")
		}
	})
}

func TestBoard_WinCombinations(t *testing.T) {
	winCombos := [][3]int{
		{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, // Rows
		{0, 3, 6}, {1, 4, 7}, {2, 5, 8}, // Columns
		{0, 4, 8}, {2, 4, 6}, // Diagonals
	}

	for _, combo := range winCombos {
		t.Run("Win combination", func(t *testing.T) {
			b := NewBoard()
			for _, idx := range combo {
				_ = b.MakeMove(idx+1, PlayerX)
			}
			winner, won := b.Win()
			if !won || winner != PlayerX {
				t.Errorf("Expected win for combination %v", combo)
			}
		})
	}
}

func TestBoard_Draw(t *testing.T) {
	t.Run("Full board no win", func(t *testing.T) {
		b := NewBoard()
		// A draw configuration:
		// X O O
		// O X O
		// X O X
		// Wait, let's use this one instead which has NO winner:
		// X O X
		// O O X
		// X X O
		moves := []struct {
			pos int
			p   Player
		}{
			{1, PlayerX}, {2, PlayerO}, {3, PlayerX},
			{4, PlayerO}, {5, PlayerO}, {6, PlayerX},
			{7, PlayerX}, {8, PlayerX}, {9, PlayerO},
		}
		for _, m := range moves {
			_ = b.MakeMove(m.pos, m.p)
		}
		if !b.Draw() {
			t.Error("Expected draw for full board with no winner")
		}
	})

	t.Run("Not a draw (empty)", func(t *testing.T) {
		b := NewBoard()
		if b.Draw() {
			t.Error("Expected not draw for empty board")
		}
	})
}

func TestBoard_StateTransitions(t *testing.T) {
	t.Run("State transition on move", func(t *testing.T) {
		b := NewBoard()
		err := b.MakeMove(1, PlayerX)
		if err != nil {
			t.Fatalf("Expected no error on make move: %v", err)
		}
		if b.Cells[0] != PlayerX {
			t.Errorf("Expected cell 1 to be X, got %v", b.Cells[0])
		}
	})
}
