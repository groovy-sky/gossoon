package core

import (
    "testing"
)

func TestMovementAndCollision(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    tetromino := [][]int{{1, 1, 1, 1}}
    x, y := 3, 5

    // Move left
    newx, ok := moveLeft(tetromino, x, y, board)
    if !ok {
        t.Errorf("Expected movement to the left to succeed, but failed")
    }
    if newx != 2 {
        t.Errorf("Expected left movement to result in x=2, got x=%d", newx)
    }

    // Move right (should be blocked at edge)
    newx, ok = moveRight(tetromino, x, y, board)
    if ok {
        t.Errorf("Expected right movement to fail due to boundary collision")
    }
}

func TestHardDrop(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    tetromino := [][]int{{1, 1}, {1, 1}}
    x, y := 3, 5

    // Hard drop should move to bottom or collision point
    newy, ok := hardDrop(tetromino, x, y, board)
    if !ok {
        t.Errorf("Expected hard drop to succeed")
    }
    if newy != 19 {
        t.Errorf("Expected hard drop to reach bottom row (row 19), got row %d", newy)
    }
}

func TestLocking(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    tetromino := [][]int{{1, 1}, {1, 1}}
    x, y := 3, 5

    // Lock should place piece on board and return true
    locked := lock(tetromino, x, y, board)
    if !locked {
        t.Errorf("Expected locking to succeed")
    }
}

func TestCollisionDetection(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    tetromino := [][]int{{1, 1}, {1, 1}}
    x, y := 3, 5

    // Check collision with wall (left edge)
    collided, _ := checkCollision(tetromino, x-1, y, board)
    if !collided {
        t.Errorf("Expected collision with left wall at x-1 to be detected")
    }
}

func TestRotation(t *testing.T) {
    tetromino := [][]int{{1, 1}, {1, 1}}
    rotated := rotateClockwise(tetromino)
    if len(rotated) != 4 || rotated[0][0] != 1 || rotated[1][0] != 1 || rotated[2][0] != 1 || rotated[3][0] != 1 {
        t.Errorf("Expected rotation to produce a vertical tetromino, got %v", rotated)
    }
}

func TestSoftDrop(t *testing.T) {
    board := make([][]int, 20)
    for i := range board {
        board[i] = make([]int, 10)
    }
    tetromino := [][]int{{1, 1}, {1, 1}}
    x, y := 3, 5

    // Soft drop should move down by one
    newy, ok := softDrop(tetromino, x, y, board)
    if !ok {
        t.Errorf("Expected soft drop to succeed")
    }
    if newy != 6 {
        t.Errorf("Expected soft drop to result in y=6, got y=%d", newy)
    }
}