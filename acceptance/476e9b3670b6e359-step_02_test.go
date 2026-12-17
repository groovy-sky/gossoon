package game

import (
	"testing"
)

func TestGameCoreInitialization(t *testing.T) {
	// Initialize a new game instance
	game := New()

	// Check if the board is initialized correctly (10 columns, 20 rows)
	if game.board.cols != 10 || game.board.rows != 20 {
		t.Errorf("Board dimensions incorrect: got (%d,%d), want (10,20)", game.board.cols, game.board.rows)
	}

	// Check if the score, level, and lines cleared are initialized to zero
	if game.score != 0 || game.level != 1 || game.linesCleared != 0 {
		t.Errorf("Initial state incorrect: got (score=%d, level=%d, linesCleared=%d), want (0, 1, 0)", game.score, game.level, game.linesCleared)
	}

	// Check if the current tetromino is nil or valid at initialization
	if game.currentTetromino != nil {
		t.Errorf("Current tetromino should be nil at initialization, got %v", game.currentTetromino)
	}
}
