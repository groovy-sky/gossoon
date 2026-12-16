package core

import (
    "fmt"
    "testing"
)

func TestPieceRotation(t *testing.T) {
    // Create a piece with initial rotation 0
    piece := Piece{Shape: [4][4]int{{1, 0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 0}}, X: 3, Y: 0, Rotation: 0}

    // Rotate once (should go to rotation 1)
    piece.rotate()
    if piece.Rotation != 1 {
        t.Errorf("Expected rotation to become 1 after rotate(), got %d", piece.Rotation)
    }

    // Rotate again (should go to rotation 2)
    piece.rotate()
    if piece.Rotation != 2 {
        t.Errorf("Expected rotation to become 2 after second rotate(), got %d", piece.Rotation)
    }

    // Rotate a third time (should go to rotation 3)
    piece.rotate()
    if piece.Rotation != 3 {
        t.Errorf("Expected rotation to become 3 after third rotate(), got %d", piece.Rotation)
    }

    // Rotate fourth time (should reset to 0)
    piece.rotate()
    if piece.Rotation != 0 {
        t.Errorf("Expected rotation to reset to 0 after fourth rotate(), got %d", piece.Rotation)
    }
}

func TestMoveLeftRightBounds(t *testing.T) {
    // Create a game with a piece at edge positions
    g := &Game{Board: [20][10]int{}, CurrentPiece: Piece{X: 0, Y: 0, Rotation: 0}}

    // Test moveLeft from left boundary (should fail)
    if g.moveLeft() {
        t.Errorf("Expected moveLeft to return false at X=0, got true")
    }

    // Test moveRight from right boundary (should fail)
    g.CurrentPiece.X = 9
    if g.moveRight() {
        t.Errorf("Expected moveRight to return false at X=9, got true")
    }
}

func TestSoftDropCollision(t *testing.T) {
    // Create a game with piece that will collide when trying to drop
    g := &Game{Board: [20][10]int{}, CurrentPiece: Piece{X: 3, Y: 0, Rotation: 0}}

    // Set board cell at (1,4) to 1 to simulate collision
    g.Board[1][4] = 1

    // Attempt soft drop
    if g.currentPieceCanMoveDown(g.CurrentPiece) {
        t.Errorf("Expected currentPieceCanMoveDown to return false due to collision, got true")
    }
}

func TestHardDrop(t *testing.T) {
    // Create a game with piece that will collide when dropping
    g := &Game{Board: [20][10]int{}, CurrentPiece: Piece{X: 3, Y: 0, Rotation: 0}}

    // Set board cell at (1,4) to 1 to simulate collision
    g.Board[1][4] = 1

    // Hard drop should stop when it hits a collision
    g.hardDrop()

    // The piece should not have moved down
    if g.CurrentPiece.Y != 0 {
        t.Errorf("Expected hardDrop to not move the piece, got Y=%d", g.CurrentPiece.Y)
    }
}