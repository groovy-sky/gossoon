package test

import (
	"testing"
)

func TestCollisionBoundaries(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewTetromino('I')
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
	piece := NewTetromino('O')
	piece.Rotate()
	if len(piece.Shape()) != 2 || len(piece.Shape()[0]) != 2 {
		t.Fatalf("Expected 2x2 shape after rotation, got %v", piece.Shape())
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
	piece := NewTetromino('I')
	b.HardDrop(piece)
	if piece.Y != 19 {
		t.Fatalf("Expected piece to lock at Y=19, got %d", piece.Y)
	}
}

func TestScoringAndLevels(t *testing.T) {
	s := NewScore()
	s.AddLines(4)
	if s.Score != 800 {
		t.Fatalf("Expected score of 800, got %d", s.Score)
	}
	if s.Level != 2 {
		t.Fatalf("Expected level 2, got %d", s.Level)
	}
}

func TestGameOverBehavior(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(19)
	gameOver := b.IsGameOver()
	if !gameOver {
		t.Fatalf("Expected game over, got false")
	}
}
