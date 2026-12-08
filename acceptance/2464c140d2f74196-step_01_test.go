package game

// +build !integration

import (
    "testing"
)

func TestNewGame(t *testing.T) {
    g := NewGame()
    if g == nil {
        t.Fatal("NewGame should return a non-nil Game")
    }
    if len(g.Board) != 20 {
        t.Errorf("Expected board size of 20, got %d", len(g.Board))
    }
    if g.Score != 0 {
        t.Errorf("Score should be 0, got %d", g.Score)
    }
}

func TestGameReset(t *testing.T) {
    g := NewGame()
    g.Reset()
    if len(g.Board) != 20 {
        t.Errorf("Board size after reset should be 20")
    }
    if g.Score != 0 {
        t.Errorf("Score should be 0 after reset")
    }
    if g.Lines != 0 {
        t.Errorf("Lines count should be 0 after reset")
    }
}

func TestGameOver(t *testing.T) {
    g := NewGame()
    // Simulate a full board (game over condition)
    for i := 0; i < 20; i++ {
        for j := 0; j < 10; j++ {
            if i < 19 && j < 9 {
                g.Board[i][j] = 1
            }
        }
    }
    // Check if game is over
    if !g.IsGameOver() {
        t.Errorf("Game should be over when board is full")
    }
}

func TestClearLines(t *testing.T) {
    g := NewGame()
    // Fill the top row with pieces
    for j := 0; j < 10; j++ {
        g.Board[0][j] = 1
    }
    
g.ClearLines()
    if len(g.Board) != 20 {
        t.Errorf("Board size should remain unchanged")
    }
    // After clearing, the top row should be empty
    if g.Board[0][0] != 0 {
        t.Errorf("Top row should be cleared after line removal")
    }
}

func TestMovePiece(t *testing.T) {
    g := NewGame()
    // Create a piece and place it at (1,1)
    piece := &Piece{Shape: [4][4]int{{0, 0, 0, 0}, {1, 1, 1, 1}, {0, 0, 0, 0}, {0, 0, 0, 0}}, X: 1, Y: 1}
    g.Current = piece
    
    // Move right by one
    moved := g.MovePiece(1, 0)
    if !moved {
        t.Errorf("MovePiece should return true when movement is valid")
    }
}