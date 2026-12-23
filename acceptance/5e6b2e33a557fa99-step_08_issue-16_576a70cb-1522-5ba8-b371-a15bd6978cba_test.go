package test

import (
	"testing"
)

func TestCollisionBoundaries(t *testing.T) {
	b := NewBoard(10, 20)
	shape := NewTetromino('I')
	shape.X = 9
	if !CheckCollision(b, shape) {
		t.Fatalf("Expected collision at X=9, got no collision")
	}
	shape.X = -1
	if !CheckCollision(b, shape) {
		t.Fatalf("Expected collision at X=-1, got no collision")
	}
}

func TestRotation(t *testing.T) {
	shape := NewTetromino('O')
	rotated := Rotate(shape)
	if len(rotated.Cells()) != 4 {
		t.Fatalf("Expected 4 cells after rotation, got %d", len(rotated.Cells()))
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
	shape := NewTetromino('I')
	shape.Y = 19
	if !HardDrop(b, shape) {
		t.Fatalf("Expected hard drop to lock piece")
	}
	if b.IsFull() {
		t.Fatalf("Board should not be full after hard drop")
	}
}

func TestScoringAndLevels(t *testing.T) {
	s := NewScore()
	s.AddLinesCleared(10)
	if s.Score != 100 || s.Level != 2 {
		t.Fatalf("Expected score=100, level=2, got score=%d, level=%d", s.Score, s.Level)
	}
}

func TestGameOverBehavior(t *testing.T) {
	b := NewBoard(10, 20)
	b.FillRow(0)
	if !IsGameOver(b) {
		t.Fatalf("Expected game over after filling top row")
	}
}
