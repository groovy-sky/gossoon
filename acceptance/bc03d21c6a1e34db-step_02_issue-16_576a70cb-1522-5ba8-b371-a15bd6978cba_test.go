package game

import (
	"testing"
)

func TestBoardDimensions(t *testing.T) {
	b := NewBoard()
	if b.Width() != 10 {
		t.Errorf("expected width 10, got %d", b.Width())
	}
	if b.Height() != 20 {
		t.Errorf("expected height 20, got %d", b.Height())
	}
}

func TestBoardInitialization(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		for j := 0; j < b.Height(); j++ {
			if b.Cell(i, j) != 0 {
				t.Errorf("cell (%d,%d) is non-zero after initialization", i, j)
			}
		}
	}
}
