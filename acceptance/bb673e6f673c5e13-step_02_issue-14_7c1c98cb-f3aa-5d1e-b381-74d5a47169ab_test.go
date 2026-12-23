package board

import (
	"testing"
)

func TestBoardDimensions(t *testing.T) {
	b := NewBoard()
	if b.Width() != 10 || b.Height() != 20 {
		t.Fatalf("got %dx%d, want 10x20", b.Width(), b.Height())
	}
	if !b.IsWithinBounds(0, 0) || !b.IsWithinBounds(9, 19) {
		t.Fatal("board bounds check failed for valid coordinates")
	}
}

func TestCollisionDetection(t *testing.T) {
	b := NewBoard()
	tetromino := NewTetromino('I')
	if !b.IsColliding(tetromino, 0, 0) {
		t.Fatal("expected collision at board edge")
	}
	if b.IsColliding(tetromino, 5, 10) {
		t.Fatal("unexpected collision in empty space")
	}
}
