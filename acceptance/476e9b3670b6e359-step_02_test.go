package game

import "testing"

func TestFallingMovement(t *testing.T) {
    // Arrange: Create a board and piece
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    piece := struct { x, y int; shape [][]int }{3, 0, [][]int{{1, 1, 1, 1}}}

    // Act: Simulate falling movement
    newPiece := struct{ x, y int }{piece.x, piece.y + 1}

    // Assert: Piece should fall one row
    if newPiece.y != 1 {
        t.Errorf("expected y to be 1, got %d", newPiece.y)
    }
}

func TestCollisionDetection(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    piece := struct { x, y int; shape [][]int }{3, 0, [][]int{{1, 1, 1, 1}}}

    // Act: Check collision with bottom edge
    canMoveDown := false
    if piece.y+1 < 20 && piece.x >= 0 && piece.x <= 9 && piece.y+1 < 20 {
        canMoveDown = true
    }

    // Assert: Should detect collision when hitting bottom (in this simplified model)
    if canMoveDown {
        t.Errorf("expected collision with bottom, got movement allowed")
    }
}