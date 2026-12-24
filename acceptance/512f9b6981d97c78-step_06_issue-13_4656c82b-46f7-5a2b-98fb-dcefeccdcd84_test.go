package game

import (
	"testing"
)

func TestGameOverDetection(t *testing.T) {
	g := NewGame()
	g.board = &board{cells: make([][]bool, 20), locked: true}
	for i := 0; i < 10; i++ {
		g.board.cells[0][i] = true
	}
	if !g.isGameOver() {
		t.Fatalf("Expected game over, but got false")
	}
}

func TestRestartFunctionality(t *testing.T) {
	g := NewGame()
	g.board.locked = true
	if g.restart() == nil {
		t.Fatalf("Expected non-nil error on restart, but got nil")
	}
	if !g.board.locked {
		t.Fatalf("Board should remain locked after restart")
	}
}
