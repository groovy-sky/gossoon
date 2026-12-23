package game

import (
	"testing"
)

func TestLineClearing(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		b.SetCell(i, 18, 1)
	}
	if !b.ClearLines() {
		t.Fatalf("Line clearing failed for full line")
	}
	if b.Score() != 100 {
		t.Fatalf("Score is %d, want 100 after line clear", b.Score())
	}
}

func TestGameOverDetection(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		b.SetCell(i, 19, 1)
	}
	if !b.IsGameOver() {
		t.Fatalf("Game over not detected when board is full")
	}
}

func TestLevelProgression(t *testing.T) {
	b := NewBoard()
	b.IncrementScore(1000)
	if b.Level() != 2 {
		t.Fatalf("Level is %d, want 2 after 1000 points", b.Level())
	}
}

func TestLockingAndLineClearing(t *testing.T) {
	b := NewBoard()
	p := NewTetromino('I')
	b.PlaceTetromino(p, 4, 19)
	if !b.ClearLines() {
		t.Fatalf("Line clearing failed after locking tetromino")
	}
	if b.Score() != 100 {
		t.Fatalf("Score is %d, want 100 after line clear", b.Score())
	}
}
