package test

import (
	"testing"
)

func TestCollisionBoundaries(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewPiece('I')
	piece.X = 9
	if !CheckCollision(b, piece) {
		t.Fatalf("Expected collision at X=9, got no collision")
	}
	piece.X = -1
	if !CheckCollision(b, piece) {
		t.Fatalf("Expected collision at X=-1, got no collision")
	}
}

func TestRotation(t *testing.T) {
	piece := NewPiece('T')
	piece.Rotate()
	if len(piece.Shape()) != 4 {
		t.Fatalf("Expected 4 blocks after rotation, got %d", len(piece.Shape()))
	}
}

func TestLineClearing(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(0)
	cleared := b.ClearLines()
	if cleared != 1 {
		t.Fatalf("Expected 1 line cleared, got %d", cleared)
	}
}

func TestHardDropAndLocking(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewPiece('O')
	b.HardDrop(piece)
	if piece.Y != 18 {
		t.Fatalf("Expected piece to lock at Y=18, got %d", piece.Y)
	}
}

func TestScoringAndLevels(t *testing.T) {
	s := NewScoring()
	s.AddLinesCleared(4)
	if s.Score != 400 {
		t.Fatalf("Expected score of 400, got %d", s.Score)
	}
	if s.Level != 2 {
		t.Fatalf("Expected level 2, got %d", s.Level)
	}
}

func TestGameOverBehavior(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(19)
	gameOver := IsGameOver(b)
	if !gameOver {
		t.Fatalf("Expected game over, got false")
	}
}
