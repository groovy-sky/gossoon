package tetris

import "testing"

func TestCollision(t *testing.T) {
    var board = make([][]byte, 20, 10)
    for i := range board {
        if len(board[i]) != 10 {
            t.Fatalf("row %d length %d, want 10", i, len(board[i]))
        }
    }
}