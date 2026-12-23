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
		t.Errorf("Expected line to clear at row 18")
	}
	if b.Cell(0, 18) != 0 {
		t.Errorf("Line clearing failed for cell (0,18)")
	}
}

func TestScoring(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		b.SetCell(i, 18, 1)
	}
	linesCleared := b.ClearLines()
	if linesCleared != 1 {
		t.Errorf("Expected 1 line cleared, got %d", linesCleared)
	}
	score := b.Score()
	if score != 100 {
		t.Errorf("Expected score 100 after clearing 1 line, got %d", score)
	}
}

func TestGameOver(t *testing.T) {
	b := NewBoard()
	for i := 0; i < b.Width(); i++ {
		b.SetCell(i, 19, 1)
	}
	if !b.IsGameOver() {
		t.Errorf("Expected game over after filling bottom row")
	}
}

func TestLevelProgression(t *testing.T) {
	b := NewBoard()
	for i := 0; i < 10; i++ {
		for j := 0; j < b.Width(); j++ {
			b.SetCell(j, 19-i, 1)
		}
		if !b.ClearLines() {
			t.Errorf("Failed to clear lines for level progression test")
		}
	}
	level := b.Level()
	if level != 5 {
		t.Errorf("Expected level 5 after clearing 10 lines, got %d", level)
	}
}
