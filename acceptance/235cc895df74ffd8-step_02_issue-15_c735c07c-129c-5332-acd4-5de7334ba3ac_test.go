package game

import (
	"testing"
)

func TestBoardSize(t *testing.T) {
	b := NewBoard()
	if b.Width() != 10 {
		t.Fatalf("got width %d, want 10", b.Width())
	}
	if b.Height() != 20 {
		t.Fatalf("got height %d, want 20", b.Height())
	}
}

func TestBoardInitialization(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		for j := 0; j < b.Height(); j++ {
			if b.Cell(i, j) != 0 {
				t.Fatalf("cell (%d,%d) is non-zero after initialization", i, j)
			}
		}
	}
}
