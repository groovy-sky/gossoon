package game

type Board struct {
	// TODO: Implement board structure
}

func NewBoard() *Board {
	// TODO: Initialize a new board with 10 columns and 20 rows
	return &Board{}
}

func (b *Board) Width() int {
	// TODO: Return the width of the board
	return 10
}

func (b *Board) Height() int {
	// TODO: Return the height of the board
	return 20
}

func (b *Board) Cell(x, y int) byte {
	// TODO: Return the cell value at (x,y)
	return 0
}
