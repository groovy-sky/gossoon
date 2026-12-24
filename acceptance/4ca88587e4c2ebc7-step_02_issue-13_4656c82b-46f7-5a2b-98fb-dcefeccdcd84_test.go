package board

import (
	"testing"
)

func TestBoardSize(t *testing.T) {
	b := NewBoard()
	if b.Width() != 10 || b.Height() != 20 {
		t.Fatalf("got %dx%d, want 10x20", b.Width(), b.Height())
	}

	// Test collision boundaries
	piece := NewTestPiece(ShapeI)
	if !b.CanMove(piece, 0, 0) {
		t.Fatal("new piece should fit in board")
	}
	if b.CanMove(piece, 10, 0) {
		t.Fatal("piece should not move beyond right boundary")
	}
	if b.CanMove(piece, -1, 0) {
		t.Fatal("piece should not move beyond left boundary")
	}
}
