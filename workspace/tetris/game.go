package tetris

import (
	"math/rand"
)

const (
	BoardWidth  = 10
	BoardHeight = 20
)

// Board represents the grid of the game.
type Board struct {
	Grid [BoardHeight][BoardWidth]int // 0 means empty, >0 is piece ID
}

// Piece represents a tetromino currently active on the board.
type Piece struct {
	Tetromino Tetromino
	Rotation  int
	X, Y      int
}

// Game holds the state of the Tetris game.
type Game struct {
	Board        Board
	Current      Piece
	Next         Piece
	Score        int
	Level        int
	LinesCleared int
	Random       *rand.Rand
	IsGameOver   bool
	IsPaused     bool
}

// NewGame initializes a new game with an optional seed for deterministic behavior.
func NewGame(seed int64) *Game {
	r := rand.New(rand.NewSource(seed))
	g := &Game{
		Random: r,
		Score:  0,
		Level:  1,
	}
	g.Next = g.spawnPiece()
	g.Current = g.Next
	g.Next = g.spawnPiece()
	return g
}

func (g *Game) spawnPiece() Piece {
	idx := g.Random.Intn(len(AllTetrominoes))
	t := AllTetrominoes[idx]
	p := Piece{
		Tetromino: t,
		Rotation:  0,
		X:         3, // Start at center-ish
		Y:         0,
	}
	return p
}

// GetPieceShape returns the current shape of the active piece.
func (g *Game) GetPieceShape() []Shape {
	return g.Current.Tetromino.Shapes[g.Current.Rotation]
}

// IsValidPosition checks if a piece can exist at the given position and rotation.
func (g *Game) IsValidPosition(p Piece) bool {
	shape := p.Tetromino.Shapes[p.Rotation]
	for _, s := range shape {
		nx, ny := p.X+s.X, p.Y+s.Y
		if nx < 0 || nx >= BoardWidth || ny < 0 || ny >= BoardHeight {
			return false
		}
		if g.Board.Grid[ny][nx] != 0 {
			return false
		}
	}
	return true
}

// LockPiece places the current piece onto the board and checks for game over.
func (g *Game) LockPiece() {
	shape := g.Current.Tetromino.Shapes[g.Current.Rotation]
	for _, s := range shape {
		nx, ny := g.Current.X+s.X, g.Current.Y+s.Y
		if nx >= 0 && nx < BoardWidth && ny >= 0 && ny < BoardHeight {
			g.Board.Grid[ny][nx] = g.Current.Tetromino.ID
		}
	}

	// Check Game Over: if any piece is at the top row
	for y := 0; y < BoardHeight; y++ {
		for x := 0; x < BoardWidth; x++ {
			if g.Board.Grid[y][x] != 0 {
				// This logic is simplified for step 1, full check in step 2
			}
		}
	}

	g.Current = g.Next
	g.Next = g.spawnPiece()

	if !g.IsValidPosition(g.Current) {
		g.IsGameOver = true
	}
}
