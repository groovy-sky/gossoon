// Package collision provides collision detection logic for Tetris game.
// It handles piece movement and grid interactions to enforce valid positions
// and detect collisions with the board or other pieces.

package collision

import (
    "fmt"
    "testing"
)

// CollisionDetector manages collision detection between a falling piece and the grid.
// It returns true if movement would result in a collision, false otherwise.

type CollisionDetector struct {
    grid   [][]int
    width  int
    height int
}

// New creates a new CollisionDetector with given dimensions.
func New(width, height int) *CollisionDetector {
    return &CollisionDetector{
        grid:   make([][]int, height),
        width:  width,
        height: height,
    }
}

// InitializeGrid sets up the game board (grid) with empty cells.
func (c *CollisionDetector) InitializeGrid() {
    for i := range c.grid {
        c.grid[i] = make([]int, c.width)
        for j := range c.grid[i] {
            c.grid[i][j] = 0 // Empty cell
        }
    }
}

// IsCollision checks if a piece movement would result in collision.
// Returns true if there is a collision, false otherwise.
func (c *CollisionDetector) IsCollision(piece [][]int, x, y int) bool {
    for i := 0; i < len(piece); i++ {
        for j := 0; j < len(piece[i]); j++ {
            if piece[i][j] == 0 { // Empty cell in piece
                continue
            }
            ni, nj := i+y, j+x
            if ni >= c.height || nj < 0 || nj >= c.width {
                return true
            }
            if c.grid[ni][nj] != 0 {
                return true
            }
        }
    }
    return false
}

// IsPieceCollision checks if a piece would collide with the current grid state.
func (c *CollisionDetector) IsPieceCollision(piece [][]int, x, y int) bool {
    for i := 0; i < len(piece); i++ {
        for j := 0; j < len(piece[i]); j++ {
            if piece[i][j] == 0 { // Empty cell in piece
                continue
            }
            ni, nj := i+y, j+x
            if ni >= c.height || nj < 0 || nj >= c.width {
                return true
            }
            if c.grid[ni][nj] != 0 {
                return true
            }
        }
    }
    return false
}

// HandlePieceDrop checks if a piece can be dropped to the next position.
func (c *CollisionDetector) HandlePieceDrop(piece [][]int, x, y int) bool {
    return !c.IsPieceCollision(piece, x, y)
}

// TestCollision returns true if there is a collision with the grid at given position.
func (c *CollisionDetector) TestCollision(piece [][]int, x, y int) bool {
    return c.IsPieceCollision(piece, x, y)
}

// Example piece for testing: I-shape
var testIShape = [][]int{
    {0, 1, 0},
    {0, 1, 0},
    {0, 1, 0},
    {0, 1, 0},
}

// Example piece for testing: T-shape
var testTShape = [][]int{
    {0, 1, 0},
    {1, 1, 1},
    {0, 1, 0},
}

func TestCollisionDetection(t *testing.T) {
    // Setup: Create a detector with 4x4 grid
    c := New(4, 4)
    c.InitializeGrid()

    // Test case 1: Piece should collide when moving outside bounds (left)
    piece := [][]int{{0, 1}, {0, 1}}
    if c.IsCollision(piece, -1, 0) {
        t.Errorf("Expected no collision at x=-1, y=0")
    }

    // Test case 2: Piece should collide when moving outside bounds (right)
    if c.IsCollision(piece, 3, 0) {
        t.Errorf("Expected no collision at x=3, y=0")
    }

    // Test case 3: Piece should collide with existing piece in grid
    c.grid[1][1] = 1
    if !c.IsCollision(piece, 0, 0) {
        t.Errorf("Expected collision at x=0, y=0 when cell (1,1) has value")
    }

    // Test case 4: Piece should not collide with empty space
    c.InitializeGrid()
    if c.IsCollision(piece, 0, 0) {
        t.Errorf("Expected no collision at x=0, y=0 when grid is empty")
    }
}

func TestPieceMovement(t *testing.T) {
    // Setup: Create a detector with 4x4 grid
    c := New(4, 4)
    c.InitializeGrid()

    // Test case 1: I-shape piece moving down (valid)
    iShape := [][]int{
        {0, 1, 0},
        {0, 1, 0},
        {0, 1, 0},
        {0, 1, 0},
    }
    if c.IsCollision(iShape, 0, 1) {
        t.Errorf("Expected no collision for I-shape at (0,1)")
    }

    // Test case 2: T-shape piece moving down (valid)
    tShape := [][]int{
        {0, 1, 0},
        {1, 1, 1},
        {0, 1, 0},
    }
    if c.IsCollision(tShape, 0, 1) {
        t.Errorf("Expected no collision for T-shape at (0,1)")
    }

    // Test case 3: I-shape piece moving to right edge (collides)
    if c.IsCollision(iShape, 1, 2) {
        t.Errorf("Expected collision for I-shape at (1,2)")
    }
}
