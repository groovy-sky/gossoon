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
		if len(shape) < 1 || len(shape[0]) < 1 {
			t.Errorf("invalid shape: %v", shape)
		}
	}
}

func TestTetrominoSpawning(t *testing.T) {
	rand.Seed(42)
	testSeed := []int{0, 1, 2, 3, 4, 5, 6}
	nextPiece := getNextPiece(testSeed)
	if nextPiece == nil {
		t.Fatalf("expected a tetromino, got nil")
	}
	if len(nextPiece.shape) != 4 || len(nextPiece.shape[0]) != 4 {
		t.Errorf("invalid shape size: %v", nextPiece.shape)
	}
}

func TestTetrominoRotation(t *testing.T) {
	shape := [][]int{{1, 1}, {0, 1}, {0, 1}}
	rotated := rotateTetromino(shape)
	if len(rotated) != 3 || len(rotated[0]) != 3 {
		t.Errorf("invalid rotation size: %v", rotated)
	}
}

func TestRandomSourceInjection(t *testing.T) {
	rand.Seed(12345)
	testSeed := []int{0, 1, 2, 3, 4, 5, 6}
	nextPiece := getNextPiece(testSeed)
	if nextPiece == nil {
		t.Fatalf("expected a tetromino, got nil")
	}
	if len(nextPiece.shape) != 4 || len(nextPiece.shape[0]) != 4 {
		t.Errorf("invalid shape size: %v", nextPiece.shape)
	}
}
