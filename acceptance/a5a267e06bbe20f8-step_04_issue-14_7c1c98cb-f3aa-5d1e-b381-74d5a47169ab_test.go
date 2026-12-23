package game

import (
	"testing"
)

func TestMovementBounds(t *testing.T) {
	g := NewGame()
	g.MoveLeft()
	if g.Piece().X() != -1 {
		t.Fatalf("unexpected X position after left move: %d", g.Piece().X())
	}
	g.MoveRight()
	if g.Piece().X() != 0 {
		t.Fatalf("unexpected X position after right move: %d", g.Piece().X())
	}
}

func TestRotationCollision(t *testing.T) {
	g := NewGame()
	g.SpawnPiece()
	if !g.RotateClockwise() {
		t.Fatalf("rotation should be possible initially")
	}
	g.MoveDown()
	g.MoveDown()
	g.MoveDown()
	if g.RotateClockwise() {
		t.Fatalf("rotation should fail due to collision")
	}
}

func TestGravityAndLocking(t *testing.T) {
	g := NewGame()
	g.SpawnPiece()
	for i := 0; i < 20; i++ {
		g.Tick()
	}
	if g.Piece().Y() != -1 {
		t.Fatalf("piece should have locked after reaching bottom")
	}
}

func TestHardDrop(t *testing.T) {
	g := NewGame()
	g.SpawnPiece()
	g.HardDrop()
	if g.Piece().Y() != -1 {
		t.Fatalf("piece should have locked after hard drop")
	}
}
