package game

import (
	"reflect"
	"testing"
)

func TestPieceMovementBounds(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewTetromino('I')
	if err := b.Spawn(piece); err != nil {
		t.Fatalf("failed to spawn piece: %v", err)
	}

	// Test left boundary
	piece.MoveLeft()
	if !b.IsCollision(piece) {
		t.Errorf("piece should collide with left boundary")
	}

	// Test right boundary
	piece.ResetPosition()
	piece.MoveRight()
	if !b.IsCollision(piece) {
		t.Errorf("piece should collide with right boundary")
	}
}

func TestPieceRotation(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewTetromino('L')
	if err := b.Spawn(piece); err != nil {
		t.Fatalf("failed to spawn piece: %v", err)
	}

	originalShape := piece.Shape()
	piece.RotateClockwise()
	if reflect.DeepEqual(originalShape, piece.Shape()) {
		t.Errorf("rotation did not change shape")
	}

	// Test rotation collision
	piece.ResetPosition()
	piece.MoveDown()
	piece.RotateClockwise()
	if !b.IsCollision(piece) {
		t.Errorf("rotated piece should collide with existing blocks")
	}
}

func TestGravityAndLocking(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewTetromino('O')
	if err := b.Spawn(piece); err != nil {
		t.Fatalf("failed to spawn piece: %v", err)
	}

	// Simulate gravity until lock
	for i := 0; i < 15; i++ {
		b.MoveDown(piece)
	}

	if !b.IsLocked(piece) {
		t.Errorf("piece should have locked after reaching bottom")
	}
}

func TestSoftDropAndHardDrop(t *testing.T) {
	b := NewBoard(10, 20)
	piece := NewTetromino('I')
	if err := b.Spawn(piece); err != nil {
		t.Fatalf("failed to spawn piece: %v", err)
	}

	// Soft drop (move down once)
	b.MoveDown(piece)
	if !b.IsCollision(piece) {
		t.Errorf("soft drop should not move past bottom")
	}

	// Hard drop (lock immediately)
	piece.ResetPosition()
	b.HardDrop(piece)
	if !b.IsLocked(piece) {
		t.Errorf("hard drop did not lock piece")
	}
}
