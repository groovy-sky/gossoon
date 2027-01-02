package core

import (
	"errors"
)

// Player represents a player in the game (X or O)
type Player string

const (
	PlayerX Player = "X"
	PlayerO Player = "O"
	Empty   Player = ""
)

// Board represents a 3x3 Tic-Tac-Toe board.
// The index corresponds to positions 1-9.
type Board struct {
	Cells [9]Player
}

// NewBoard creates a new empty board.
func NewBoard() *Board {
	return &Board{}
}

// ValidateMove checks if a move is valid (position exists and is empty).
func (b *Board) ValidateMove(pos int) error {
	if pos < 1 || pos > 9 {
		return errors.New("position out of range")
	}
	if b.Cells[pos-1] != Empty {
		return errors.New("position already occupied")
	}
	return nil
}

// MakeMove places a player's mark on the board.
func (b *Board) MakeMove(pos int, p Player) error {
	if err := b.ValidateMove(pos); err != nil {
		return err
	}
	b.Cells[pos-1] = p
	return nil
}

// Win checks if there is a winner on the board.
func (b *Board) Win() (Player, bool) {
	winningCombinations := [][3]int{
		{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, // Rows
		{0, 3, 6}, {1, 4, 7}, {2, 5, 8}, // Columns
		{0, 4, 8}, {2, 4, 6}, // Diagonals
	}

	for _, combo := range winningCombinations {
		if b.Cells[combo[0]] != Empty &&
			b.Cells[combo[0]] == b.Cells[combo[1]] &&
			b.Cells[combo[0]] == b.Cells[combo[2]] {
			return b.Cells[combo[0]], true
		}
	}
	return Empty, false
}

// Draw checks if the board is full and there is no winner.
func (b *Board) Draw() bool {
	for _, cell := range b.Cells {
		if cell == Empty {
			return false
		}
	}
	_, won := b.Win()
	return !won
}

// GameState represents the current state of a Tic-Tac-Toe game.
type GameState struct {
	Board       *Board
	CurrentTurn Player
	IsGameOver  bool
}

// NewGameState initializes a new game starting with Player X.
func NewGameState() *GameState {
	return &GameState{
		Board:       NewBoard(),
		CurrentTurn: PlayerX,
		IsGameOver:  false,
	}
}

// ProcessMove handles a move input and updates the state.
// It returns an error if the move is invalid or if the game is over.
func (g *GameState) ProcessMove(pos int) error {
	if g.IsGameOver {
		return errors.New("game is already over")
	}

	if err := g.Board.ValidateMove(pos); err != nil {
		return err
	}

	if err := g.Board.MakeMove(pos, g.CurrentTurn); err != nil {
		return err
	}

	_, won := g.Board.Win()
	if won {
		g.IsGameOver = true
		return nil
	}

	if g.Board.Draw() {
		g.IsGameOver = true
		return nil
	}

	// Switch turn
	if g.CurrentTurn == PlayerX {
		g.CurrentTurn = PlayerO
	} else {
		g.CurrentTurn = PlayerX
	}

	return nil
}

// Restart resets the game state to initial conditions.
func (g *GameState) Restart() {
	g.Board = NewBoard()
	g.CurrentTurn = PlayerX
	g.IsGameOver = false
}
