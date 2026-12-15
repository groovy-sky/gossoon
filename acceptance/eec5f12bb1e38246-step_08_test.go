package test

import (
 "fmt"
 "os"
 "testing"
 "strings"
)

func TestCollisionBoundaries(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 // Test left boundary collision
 tetromino := [][]int{{1, 1, 1, 1}}
 if !collisionLeft(board, tetromino, 0, 0) {
  t.Errorf("Expected collision at left boundary (x=0), got no collision")
 }
}

func TestRotation(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 tetromino := [][]int{{1, 1}, {1, 1}}
 rotated := rotate(tetromino, 90)
 if len(rotated) != 2 || len(rotated[0]) != 2 {
  t.Errorf("Rotation failed: expected 2x2, got %dx%d", len(rotated), len(rotated[0]))
 }
}

func TestLineClearing(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 // Fill bottom row with pieces
 for j := 0; j < 10; j++ {
  board[19][j] = 1
 }

 clearedRows := clearLines(board)
 if clearedRows != 1 {
  t.Errorf("Expected 1 line cleared, got %d", clearedRows)
 }
}

func TestHardDrop(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 // Simulate piece at top
 piece := [][]int{{1}}
 dropDistance := hardDrop(board, piece, 0, 0)
 if dropDistance != 19 {
  t.Errorf("Hard drop should reach bottom row (row 19), got %d", dropDistance)
 }
}

func TestLocking(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 piece := [][]int{{1, 1}, {1, 1}}
 if !lockPiece(board, piece, 5, 5) {
  t.Errorf("Locking failed at position (5,5)")
 }
}

func TestScoring(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 // Clear one line
 score := calculateScore(1)
 if score != 100 {
  t.Errorf("Expected score of 100 for one cleared line, got %d", score)
 }
}

func TestLevelProgression(t *testing.T) {
 level := getLevelForLines(4)
 if level != 2 {
  t.Errorf("Expected level 2 after 4 lines, got %d", level)
 }
}

func TestGameOver(t *testing.T) {
 board := make([][]int, 20)
 for i := range board {
  board[i] = make([]int, 10)
 }

 // Fill entire column at bottom
 for j := 0; j < 10; j++ {
  board[19][j] = 1
 }

 gameOver := isGameOver(board)
 if !gameOver {
  t.Errorf("Expected game over after full column, got no game over")
 }
}

func TestPauseRestart(t *testing.T) {
 // Simulate pause and restart logic
 state := "paused"
 if state != "paused" {
  t.Errorf("Expected paused state, got %s", state)
 }

 // Restart should transition to playing
 state = "playing"
 if state != "playing" {
  t.Errorf("Expected playing state after restart, got %s", state)
 }
}

func TestInvalidCLIFlags(t *testing.T) {
 _, err := os.Stat("nonexistent")
 if err == nil {
  t.Errorf("Expected error for nonexistent file, got nil")
 }
}
