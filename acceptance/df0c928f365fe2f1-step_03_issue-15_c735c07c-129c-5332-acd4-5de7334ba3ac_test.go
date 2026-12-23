package game

import (
	"math/rand"
	"testing"
)

func TestTetrominoShapes(t *testing.T) {
	shapes := getTetrominoShapes()
	if len(shapes) != 7 {
		t.Fatalf("got %d tetrominoes, want 7", len(shapes))
	}
	for _, shape := range shapes {
		if len(shape) < 4 {
			t.Fatalf("shape has %d cells, want at least 4", len(shape))
		}
	}
}

func TestTetrominoSpawning(t *testing.T) {
	board := NewBoard()
	tetra := new(Tetromino)
	spawnTetromino(board, tetra)
	if tetra.x != 3 {
		t.Fatalf("tetromino x position %d, want 3", tetra.x)
	}
	if tetra.y != 0 {
		t.Fatalf("tetromino y position %d, want 0", tetra.y)
	}
}

func TestTetrominoCollision(t *testing.T) {
	board := NewBoard()
	tetra := new(Tetromino)
	spawnTetromino(board, tetra)
	if checkCollision(board, tetra) {
		t.Fatalf("collision detected immediately after spawning")
	}
}

func TestRandomSourceInjection(t *testing.T) {
	source := rand.NewSource(12345)
	board := NewBoardWithSeed(source)
	tetra := new(Tetromino)
	spawnTetromino(board, tetra)
	if tetra.shape != getTetrominoShapes()[0] {
		t.Fatalf("tetromino shape %v, want first shape", tetra.shape)
	}
}
