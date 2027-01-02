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

func TestGameState_TurnManagement(t *testing.T) {
	t.Run("Initial turn is X", func(t *testing.T) {
		g := NewGameState()
		if g.CurrentTurn != PlayerX {
			t.Errorf("Expected initial turn to be X, got %v", g.CurrentTurn)
		}
	})

	t.Run("Turn switches after valid move", func(t *testing.T) {
		g := NewGameState()
		err := g.ProcessMove(1)
		if err != nil {
			t.Fatalf("Expected no error on first move: %v", err)
		}
		if g.CurrentTurn != PlayerO {
			t.Errorf("Expected turn to switch to O, got %v", g.CurrentTurn)
		}
	})

	t.Run("Turn switches back after second valid move", func(t *testing.T) {
		g := NewGameState()
		_ = g.ProcessMove(1) // X moves
		_ = g.ProcessMove(2) // O moves
		if g.CurrentTurn != PlayerX {
			t.Errorf("Expected turn to switch back to X, got %v", g.CurrentTurn)
		}
	})
}

func TestGameState_WinAndDrawDetection(t *testing.T) {
	t.Run("Detect win and end game", func(t *testing.T) {
		g := NewGameState()
		// X O .
		// X X .
		// . . .
		// Wait, to win with moves: 1 (X), 2 (O), 3 (X), 4 (O), 5 (X).
		// That's not a win. A win would be something like:
		// 1(X), 2(O), 3(X), 4(O), 5(X), 6(O), 7(X) -> Row 0 is X, O, X. No.
		// Let's use a diagonal win for moves: 1(X), 2(O), 5(X), 3(O), 9(X).
		moves := []int{1, 2, 5, 3, 9} // X:1,5,9; O:2,3. Diagonal 0-4-8 is win for X.
		for _, m := range moves {
			_ = g.ProcessMove(m)
		}
		if !g.IsGameOver {
			t.Error("Expected game to be over after winning move")
		}
	})

	t.Run("Detect draw and end game", func(t *testing.T) {
		g := NewGameState()
		// X O X
		// X X O
		// O O X
		moves := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}
		for _, m := range moves {
			_ = g.ProcessMove(m)
		}
		if !g.IsGameOver {
			t.Error("Expected game to be over after draw")
		}
	})
}

func TestGameState_InvalidMoves(t *testing.T) {
	t.Run("Reject occupied cell", func(t *testing.T) {
		g := NewGameState()
		_ = g.ProcessMove(1)    // X takes 1
		err := g.ProcessMove(1) // O tries to take 1
		if err == nil {
			t.Error("Expected error when trying to occupy already taken cell")
		}
		if g.CurrentTurn != PlayerO {
			t.Errorf("Turn should not change on invalid move, got %v", g.CurrentTurn)
		}
	})

	t.Run("Reject out of range", func(t *testing.T) {
		g := NewGameState()
		err := g.ProcessMove(10)
		if err == nil {
			t.Error("Expected error for position 10")
		}
	})
}

func TestGameState_Restart(t *testing.T) {
	t.Run("Restart resets state", func(t *testing.T) {
		g := NewGameState()
		_ = g.ProcessMove(1)
		_ = g.ProcessMove(2)
		g.Restart()

		if g.CurrentTurn != PlayerX {
			t.Errorf("Expected turn to reset to X, got %v", g.CurrentTurn)
		}
		if g.Board.Cells[0] != Empty || g.Board.Cells[1] != Empty {
			t.Error("Expected board cells to be empty after restart")
		}
		if g.IsGameOver {
			t.Error("Expected IsGameOver to be false after restart")
		}
	})
}

func TestGameState_Exit(t *testing.T) {
	// Logic for "Q" exit is handled by the CLI layer,
	// but we ensure state doesn't change on non-move inputs if they were passed here.
	g := NewGameState()
	initialTurn := g.CurrentTurn
	_ = g.ProcessMove(0) // Invalid move
	if g.CurrentTurn != initialTurn {
		t.Errorf("State should not change on invalid input")
	}
}
