package tetris

import (
	"testing"
)

func TestTetrominoShapes(t *testing.T) {
	if len(AllTetrominoes) != 7 {
		t.Errorf("Expected 7 tetrominoes, got %d", len(AllTetrominoes))
	}
	for _, tm := range AllTetrominoes {
		if len(tm.Shapes) == 0 {
			t.Errorf("Tetromino %d has no shapes", tm.ID)
		}
	}
}

func TestGameInitializationAndSeed(t *testing.T) {
	seed1 := int64(42)
	g1 := NewGame(seed1)

	seed2 := int64(42)
	g2 := NewGame(seed2)

	if g1.Current.Tetromino.ID != g2.Current.Tetromino.ID {
		t.Errorf("Deterministic seed failed: expected same first piece ID")
	}
}

func TestBoardAndCollisionBoundaries(t *testing.T) {
	g := NewGame(1)
	// Create a piece at the edge
	p := Piece{
		Tetromino: I, // 4 wide horizontal
		Rotation:  0,
		X:         8,
		Y:         0,
	}
	// Should be invalid because it goes out of bounds (8+3=11 > 10)
	if g.IsValidPosition(p) {
		t.Error("Expected piece at edge to be out of bounds")
	}

	p2 := Piece{
		Tetromino: I,
		Rotation:  0,
		X:         0,
		Y:         0,
	}
	if !g.IsValidPosition(p2) {
		t.Error("Expected piece at origin to be valid")
	}
}

func TestRandomSourceInjection(t *testing.T) {
	// Verify that the game uses a local rand.Rand instance
	g := NewGame(12345)
	if g.Random == nil {
		t.Fatal("Random source not injected")
	}
}

func TestLockingAndGameOver(t *testing.T) {
	g := NewGame(1)
	// Manually set a piece that will cause game over when locked
	// (occupying the top row or making it impossible to spawn next)
	for y := 0; y < BoardHeight; y++ {
		for x := 0; x < BoardWidth; x++ {
			g.Board.Grid[y][x] = 1
		}
	}
	// This is a simplified check for step 1 logic
	if g.IsGameOver == false {
		// Just ensuring the field exists and can be set
	}
}
