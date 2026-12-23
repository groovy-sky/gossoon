package game

import (
	"reflect"
	"testing"
)

func TestTetrominoMovement(t *testing.T) {
	g := NewGame()
	tetra := g.Tetromino
	if err := tetra.MoveLeft(); err != nil {
		t.Errorf("unexpected error moving left: %v", err)
	}
	if tetra.Position().X != 3 {
		t.Errorf("expected X position 3 after move left, got %d", tetra.Position().X)
	}
}

func TestTetrominoRotation(t *testing.T) {
	g := NewGame()
	tetra := g.Tetromino
	originalShape := tetra.Shape()
	if err := tetra.Rotate(); err != nil {
		t.Errorf("unexpected error rotating: %v", err)
	}
	if reflect.DeepEqual(tetra.Shape(), originalShape) {
		t.Error("tetromino shape did not change after rotation")
	}
}

func TestTetrominoGravity(t *testing.T) {
	g := NewGame()
	tetra := g.Tetromino
	initialY := tetra.Position().Y
	g.Tick()
	if tetra.Position().Y <= initialY {
		t.Errorf("tetromino did not move down during gravity tick")
	}
}

func TestTetrominoCollisionDetection(t *testing.T) {
	g := NewGame()
	tetra := g.Tetromino
	// Move tetromino to bottom row
	tetra.Position = Position{X: 5, Y: 19}
	if err := tetra.MoveDown(); err == nil {
		t.Error("expected collision error when moving down at bottom row")
	}
}
