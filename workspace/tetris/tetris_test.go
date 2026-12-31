package tetris

import (
	"github.com/groovy-sky/gossoon/workspace/tetris/game"
	"testing"
)

func TestCollision(t *testing.T) {
	engine := game.NewGameEngine(1)
	board := engine.NewBoard()

	// Place a piece past the bottom boundary (height is 20, so Y=20 collides)
	p := &game.Tetromino{
		Type:  game.I,
		Shape: []game.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}, {X: 3, Y: 0}},
		PosX:  0,
		PosY:  20,
	}

	if !engine.CheckCollision(board, p) {
		t.Errorf("Expected collision at bottom boundary")
	}

	// Place a piece in an empty spot
	p2 := &game.Tetromino{
		Type:  game.I,
		Shape: []game.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}, {X: 3, Y: 0}},
		PosX:  0,
		PosY:  0,
	}

	if engine.CheckCollision(board, p2) {
		t.Errorf("Expected no collision in empty space")
	}
}

func TestRotation(t *testing.T) {
	engine := game.NewGameEngine(1)
	board := engine.NewBoard()
	p := &game.Tetromino{
		Type:  game.I,
		Shape: []game.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}, {X: 3, Y: 0}},
		PosX:  5,
		PosY:  5,
	}

	rotated := engine.Rotate(p, board)
	if rotated.Rotate != 1 {
		t.Errorf("Expected rotation to increment")
	}
}

func TestLineClear(t *testing.T) {
	engine := game.NewGameEngine(1)
	board := engine.NewBoard()

	// Fill one line (row 0)
	for x := 0; x < 10; x++ {
		board.Grid[0][x] = 1
	}

	cleared, _ := engine.ClearLines(board)
	if cleared != 1 {
		t.Errorf("Expected 1 line cleared, got %d", cleared)
	}
}

func TestScore(t *testing.T) {
	engine := game.NewGameEngine(1)
	// score = 0 + (2 lines * 100 * level 1) = 200
	score, _ := engine.UpdateScore(0, 2, 1)
	if score != 200 {
		t.Errorf("Expected score 200, got %d", score)
	}
}
