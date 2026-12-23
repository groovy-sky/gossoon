package game

import (
	"testing"
)

func TestTetrominoMovementBounds(t *testing.T) {
	b := NewBoard()
	tetra := new(tetromino)
	if err := b.Spawn(tetra); err != nil {
		t.Fatalf("failed to spawn tetromino: %v", err)
	}
	// Test left boundary
	if tetra.MoveLeft(b) == nil {
		t.Fatalf("tetromino moved left beyond board bounds")
	}
	// Test right boundary
	for i := 0; i < 10; i++ {
		tetra.MoveRight(b)
	}
	if tetra.MoveRight(b) == nil {
		t.Fatalf("tetromino moved right beyond board bounds")
	}
}

func TestTetrominoRotationCollision(t *testing.T) {
	b := NewBoard()
	tetra := new(tetromino)
	if err := b.Spawn(tetra); err != nil {
		t.Fatalf("failed to spawn tetromino: %v", err)
	}
	// Fill bottom row to force collision
	tetra.Fill(b, 0, 19, 1)
	if tetra.RotateClockwise(b) == nil {
		t.Fatalf("tetromino rotated into occupied cell")
	}
}

func TestTetrominoGravity(t *testing.T) {
	b := NewBoard()
	tetra := new(tetromino)
	if err := b.Spawn(tetra); err != nil {
		t.Fatalf("failed to spawn tetromino: %v", err)
	}
	// Simulate gravity drop
	for i := 0; i < 20; i++ {
		if err := tetra.MoveDown(b); err != nil {
			t.Fatalf("tetromino hit bottom at step %d", i)
		}
	}
	// Should lock in place
	tetra.Lock(b)
	if b.Cell(tetra.x, tetra.y) == 0 {
		t.Fatalf("tetromino did not lock properly")
	}
}

func TestTetrominoLocking(t *testing.T) {
	b := NewBoard()
	tetra := new(tetromino)
	if err := b.Spawn(tetra); err != nil {
		t.Fatalf("failed to spawn tetromino: %v", err)
	}
	// Lock the piece
	tetra.Lock(b)
	for i := 0; i < tetra.shape().Len(); i++ {
		x, y := tetra.shape().At(i).Add(tetra.x, tetra.y)
		if b.Cell(x, y) == 0 {
			t.Fatalf("cell (%d,%d) not locked", x, y)
		}
	}
}
