package test

import (
	"testing"
)

func TestCollisionBoundaries(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewPiece('I')
	piece.X = 9
	if !CheckCollision(b, piece) {
		t.Fatalf("Expected collision at X=9")
	}
	piece.X = -1
	if !CheckCollision(b, piece) {
		t.Fatalf("Expected collision at X=-1")
	}
}

func TestRotation(t *testing.T) {
	piece := NewPiece('T')
	rotated := Rotate(piece)
	if len(rotated.Shape) != 3 || len(rotated.Shape[0]) != 3 {
		t.Fatalf("Invalid rotation shape: %v", rotated.Shape)
	}
}

func TestLineClearing(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(0)
	cleared := ClearLines(b)
	if cleared != 1 {
		t.Fatalf("Expected 1 line cleared, got %d", cleared)
	}
}

func TestHardDropAndLocking(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewPiece('O')
	if !HardDrop(b, piece) {
		t.Fatalf("Failed to hard drop")
	}
	if CheckCollision(b, piece) {
		t.Fatalf("Piece should be locked after hard drop")
	}
}

func TestScoringAndLevels(t *testing.T) {
	s := NewScoring()
	s.AddLinesCleared(10)
	if s.Score != 100 || s.Level != 2 {
		t.Fatalf("Expected score=100, level=2; got score=%d, level=%d", s.Score, s.Level)
	}
}

func TestGameOverBehavior(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(0)
	if !IsGameOver(b) {
		t.Fatalf("Expected game over")
	}
}
