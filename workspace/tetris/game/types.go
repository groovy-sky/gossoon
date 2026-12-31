package game

type PieceType int

const (
	I PieceType = iota
	J
	L
	O
	S
	T
	Z
)

type Point struct {
	X, Y int
}

type Tetromino struct {
	Type   PieceType
	Shape  []Point // Relative to PosX, PosY
	PosX   int
	PosY   int
	Rotate int
}

type Board struct {
	Width  int
	Height int
	Grid   [][]int // 0 means empty, otherwise PieceType + 1
}

type GameState struct {
	Board        *Board
	CurrentPiece *Tetromino
	NextPiece    *Tetromino
	Score        int
	Level        int
	LinesCleared int
	IsGameOver   bool
	IsPaused     bool
}

func NewBoard(w, h int) *Board {
	grid := make([][]int, h)
	for i := range grid {
		grid[i] = make([]int, w)
	}
	return &Board{Width: w, Height: h, Grid: grid}
}

func (p *Tetromino) GetAbsolutePoints() []Point {
	points := make([]Point, len(p.Shape))
	for i, pt := range p.Shape {
		points[i] = Point{X: p.PosX + pt.X, Y: p.PosY + pt.Y}
	}
	return points
}
