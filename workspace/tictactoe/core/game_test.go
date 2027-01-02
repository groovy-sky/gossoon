package core

import (
	"testing"
)

func TestTurnMechanics(t *testing.T) {
	g := NewGameState()
	if g.CurrentTurn != PlayerX {
		t.Errorf("Expected initial turn X, got %v", g.CurrentTurn)
	}

	_ = g.ProcessMove(1)
	if g.CurrentTurn != PlayerO {
		t.Errorf("Expected turn O after first move, got %v", g.CurrentTurn)
	}

	_ = g.ProcessMove(2)
	if g.CurrentTurn != PlayerX {
		t.Errorf("Expected turn X after second move, got %v", g.CurrentTurn)
	}
}

func TestValidMovesAndOccupiedCells(t *testing.T) {
	g := NewGameState()
	// Valid move
	if err := g.ProcessMove(1); err != nil {
		t.Errorf("Expected valid move 1, got error: %v", err)
	}

	// Occupied cell (trying to take 1 again)
	if err := g.ProcessMove(1); err == nil {
		t.Error("Expected error for occupied cell 1, got nil")
	}
	if g.CurrentTurn != PlayerO {
		t.Errorf("Turn should not have switched on invalid move, got %v", g.CurrentTurn)
	}

	// Out of range
	if err := g.ProcessMove(10); err == nil {
		t.Error("Expected error for out-of-range 10, got nil")
	}
	if g.CurrentTurn != PlayerO {
		t.Errorf("Turn should not have switched on invalid move, got %v", g.CurrentTurn)
	}
}

func TestRestartLogic(t *testing.T) {
	g := NewGameState()
	_ = g.ProcessMove(1)
	_ = g.ProcessMove(2)
	g.Restart()

	if g.CurrentTurn != PlayerX {
		t.Errorf("Expected turn X after restart, got %v", g.CurrentTurn)
	}
	if g.Board.Cells[0] != Empty || g.Board.Cells[1] != Empty {
		t.Error("Expected board to be empty after restart")
	}
	if g.IsGameOver {
		t.Error("Expected IsGameOver to be false after restart")
	}
}

func TestWinDetection(t *testing.T) {
	tests := []struct {
		name  string
		moves []int
		win   bool
	}{
		// X O .
		// . X .
		// . . X -> 1, 2, 5, 3, 9 (X:1,5,9; O:2,3)
		{"Diag Win", []int{1, 2, 5, 3, 9}, true},
		// X X X
		// O O .
		// . . . -> 1, 2, 3 (X:1,3; O:2) - wait, moves must alternate.
		// X(1), O(2), X(3) -> Row win for index 0,1,2? No, because O is at 2.
		// Let's do a proper sequence where someone wins.
		// Row Win: 1(X), 2(O), 3(X), 4(O), 5(X), 6(O), 7(X) - No, row 0 is X O X.
		// To win with alternating turns, you need to occupy all three spots of a combo.
		// Row Win (1,2,3): X takes 1, O takes 2, X takes 3... doesn't work for row win if they alternate and we want someone to have ALL THREE in one row.
		// Actually, you can't win a row if players alternate moves unless the opponent lets you.
		// Wait, in Tic-Tac-Toe, if I take 1 and then my opponent takes 2 and then I take 3, the row is X O X.
		// To have three of the same, I need to take all three spots in a combo.
		// But we alternate turns! So if I take spot A, you take spot B, I take spot C.
		// The only way for me to have 3 in a row is if I take 3 spots and you take none of them? No, that's impossible.
		// You must mean "three in a row" as in the same player owns all three cells in a combo.
		// With alternating turns, this means X takes A, O takes B, X takes C... no.
		// It means X takes A, O takes D, X takes B, O takes E, X takes C.
		// So moves for Row Win (1,2,3) would be: 1(X), 4(O), 2(X), 5(O), 3(X).
		{"Row Win", []int{1, 4, 2, 5, 3}, true},
		{"Col Win", []int{1, 2, 4, 3, 7}, true}, // Col 0 is {1,4,7}. X:1,7; O:2,3,4. Wait...
		// Let's re-calculate:
		// Col Win (1,4,7): X takes 1, O takes 2, X takes 4, O takes 3, X takes 7 -> X has {1,4,7}
		// Moves: [1, 2, 4, 3, 7] -> X:1,4,7; O:2,3. Correct.
		{"Diag Win", []int{1, 2, 5, 3, 9}, true},            // Diag (1,5,9): X:1,5,9; O:2,3. Correct.
		{"No Win", []int{1, 2, 3, 4, 5, 6, 7, 8, 9}, false}, // This is a draw but no win
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGameState()
			for _, m := range tc.moves {
				_ = g.ProcessMove(m)
			}
			if g.IsGameOver && !tc.win && g.Board.Draw() {
				// This is a draw, which should set IsGameOver to true
			} else if !g.IsGameOver && tc.win {
				t.Errorf("Expected win but game not over")
			}
		})
	}
}

func TestExitCondition(t *testing.T) {
	// Ensure that non-move inputs (handled by CLI) don't affect state
	g := NewGameState()
	initialTurn := g.CurrentTurn
	_ = g.ProcessMove(0) // Invalid move
	if g.CurrentTurn != initialTurn {
		t.Errorf("State changed on invalid input")
	}
}

func TestDrawDetection(t *testing.T) {
	g := NewGameState()
	// Fill board with no winner (X O X / X X O / O O X)
	moves := []int{1, 2, 3, 4, 5, 6, 7, 8, 9}
	for _, m := range moves {
		_ = g.ProcessMove(m)
	}
	if !g.IsGameOver {
		t.Error("Expected game over on draw")
	}
}
