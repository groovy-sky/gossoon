package core

import "errors"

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
