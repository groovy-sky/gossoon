package pieces

import (
	"math/rand"
	"testing"
)

func TestTetrominoShapes(t *testing.T) {
	shapes := getTetrominoShapes()
	if len(shapes) != 7 {
		t.Fatalf("expected 7 tetrominoes, got %d", len(shapes))
	}
	for _, shape := range shapes {
		if len(shape) < 1 {
			t.Errorf("shape has no cells")
		}
	}
}

func TestTetrominoSpawning(t *testing.T) {
	rand.Seed(42)
	board := NewBoard(10, 20)
	piece := spawnRandomPiece(board, rand.NewSource(42))
	if piece == nil {
		t.Fatal("spawned piece is nil")
	}
	if piece.x != 3 || piece.y != 0 {
		t.Errorf("piece spawned at (%d,%d), want (3,0)", piece.x, piece.y)
	}
}

func TestTetrominoRotation(t *testing.T) {
	shapes := getTetrominoShapes()
	for _, shape := range shapes {
		rotated := rotateShape(shape)
		if len(rotated) != len(shape) {
			t.Errorf("rotation changed shape size for %v", shape)
		}
	}
}

func TestTetrominoCollision(t *testing.T) {
	board := NewBoard(10, 20)
	piece := &Piece{x: 3, y: 0, shape: getTetrominoShapes()[0]}
	if hasCollision(board, piece) {
		t.Error("piece should not collide at spawn position")
	}
}
