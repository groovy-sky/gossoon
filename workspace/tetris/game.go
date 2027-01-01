package tetris

import (
	"fmt"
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

// Rotate attempts to rotate the current piece clockwise and returns true if successful.
func (g *Game) Rotate() bool {
	newRotation := (g.Current.Rotation + 1) % len(g.Current.Tetromino.Shapes)
	tempPiece := g.Current
	tempPiece.Rotation = newRotation

	if g.IsValidPosition(tempPiece) {
		g.Current = tempPiece
		return true
	}
	return false
}

// Move moves the piece in a given direction and returns true if the move is valid.
func (g *Game) Move(dx, dy int) bool {
	newPiece := g.Current
	newPiece.X += dx
	newPiece.Y += dy
	if g.IsValidPosition(newPiece) {
		g.Current = newPiece
		return true
	}
	return false
}

// Drop moves the piece down by one row and locks it if it hits something.
func (g *Game) Drop() {
	if !g.Move(0, 1) {
		g.LockPiece()
	}
}

// HardDrop immediately locks the piece at its lowest possible position.
func (g *Game) HardDrop() {
	for g.Move(0, 1) {
		// Keep moving down until Move returns false
	}
	g.LockPiece()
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

	g.clearLines()

	g.Current = g.Next
	g.Next = g.spawnPiece()

	if !g.IsValidPosition(g.Current) {
		g.IsGameOver = true
	}
}

func (g *Game) clearLines() {
	lines := 0
	for y := 0; y < BoardHeight; y++ {
		full := true
		for x := 0; x < BoardWidth; x++ {
			if g.Board.Grid[y][x] == 0 {
				full = false
				break
			}
		}

		if full {
			lines++
			for i := y; i > 0; i-- {
				g.Board.Grid[i] = g.Board.Grid[i-1]
			}
			// Clear top row
			for x := 0; x < BoardWidth; x++ {
				g.Board.Grid[0][x] = 0
			}
		}
	}

	if lines > 0 {
		g.LinesCleared += lines
		g.Score += lines * 100 * g.Level
		if g.LinesCleared >= (g.Level * 10) {
			g.Level++
		}
	}
}

// Render prints the game state to the terminal using ANSI escape codes.
func (g *Game) Render() string {
	output := ""
	// Clear screen and move cursor to home
	output += "\033[H\033[J"

	for y := 0; y < BoardHeight; y++ {
		for x := 0; x < BoardWidth; x++ {
			cellID := g.Board.Grid[y][x]
			// Check if current piece occupies this cell
			shape := g.Current.Tetromino.Shapes[g.Current.Rotation]
			isCurrent := false
			for _, s := range shape {
				if g.Current.X+s.X == x && g.Current.Y+s.Y == y {
					isCurrent = true
					break
				}
			}

			if isCurrent {
				output += "■" // Current piece representation
			} else if cellID != 0 {
				output += "█" // Locked piece representation
			} else {
				output += "·" // Empty space
			}
		}
		output += "\n"
	}

	output += fmt.Sprintf("Score: %d | Level: %d | Lines: %d\n", g.Score, g.Level, g.LinesCleared)
	if g.IsGameOver {
		output += "GAME OVER"
	} else if g.IsPaused {
		output += "PAUSED"
	}

	return output
}

// Pause toggles the paused state.
func (g *Game) Pause() {
	g.IsPaused = !g.IsPaused
}

// Restart resets the game state.
func (g *Game) Restart() {
	*g = *NewGame(0) // Reset to default seed or handle properly
	// Note: In a real app, we'd pass the original seed back if needed.
}
