package game

import (
	"testing"
)

func TestTetrominoShapes(t *testing.T) {
	shapes := getTetrominoShapes()
	if len(shapes) != 7 {
		t.Fatalf("expected 7 tetrominoes, got %d", len(shapes))
	}
	for _, shape := range shapes {
		if len(shape) < 4 {
			t.Errorf("shape has fewer than 4 cells: %v", shape)
		}
	}
}

func TestTetrominoSpawning(t *testing.T) {
	board := NewBoard()
	tetra := new(Tetromino)
	spawnTetromino(board, tetra)
	if tetra.x != 3 {
		t.Errorf("expected x=3, got %d", tetra.x)
	}
	if tetra.y != 0 {
		t.Errorf("expected y=0, got %d", tetra.y)
	}
}

func TestTetrominoCollisionDetection(t *testing.T) {
	board := NewBoard()
	tetra := new(Tetromino)
	tetra.x = 9
	tetra.y = 0
	if !checkCollision(board, tetra) {
		t.Error("expected collision at board edge")
	}
	tetra.x = 3
	tetra.y = 19
	if !checkCollision(board, tetra) {
		t.Error("expected collision at bottom of board")
	}
}

func TestTetrominoRotation(t *testing.T) {
	tetra := new(Tetromino)
	rotateTetromino(tetra, 1)
	if len(tetra.shape) != 4 {
		t.Errorf("rotation failed: shape length is %d", len(tetra.shape))
	}
}
