package game

import (
	"math/rand"
)

type GameEngine struct {
	Rand *rand.Rand
}

func NewGameEngine(seed int64) *GameEngine {
	return &GameEngine{
		Rand: rand.New(rand.NewSource(seed)),
	}
}

func (e *GameEngine) NewBoard() *Board {
	return NewBoard(10, 20)
}

func (e *GameEngine) SpawnPiece() *Tetromino {
	types := []PieceType{I, J, L, O, S, T, Z}
	t := types[e.Rand.Intn(len(types))]

	var shape []Point
	switch t {
	case I:
		shape = []Point{{0, 0}, {1, 0}, {2, 0}, {3, 0}}
	case J:
		shape = []Point{{0, 0}, {0, 1}, {1, 1}, {2, 1}}
	case L:
		shape = []Point{{2, 0}, {2, 1}, {2, 2}, {1, 2}}
	case O:
		shape = []Point{{0, 0}, {1, 0}, {0, 1}, {1, 1}}
	case S:
		shape = []Point{{1, 0}, {2, 0}, {1, 1}, {2, 1}}
	case T:
		shape = []Point{{1, 0}, {0, 1}, {2, 1}, {1, 1}}
	case Z:
		shape = []Point{{0, 0}, {1, 0}, {0, 1}, {-1, 1}}
	}

	return &Tetromino{
		Type:   t,
		Shape:  shape,
		PosX:   3,
		PosY:   0,
		Rotate: 0,
	}
}

func (e *GameEngine) CheckCollision(b *Board, p *Tetromino) bool {
	for _, pt := range p.GetAbsolutePoints() {
		if pt.X < 0 || pt.X >= b.Width || pt.Y < 0 || pt.Y >= b.Height {
			return true
		}
		if b.Grid[pt.Y][pt.X] != 0 {
			return true
		}
	}
	return false
}

func (e *GameEngine) Rotate(p *Tetromino, b *Board) *Tetromino {
	newShape := make([]Point, len(p.Shape))
	for i, pt := range p.Shape {
		newShape[i] = Point{X: -pt.Y, Y: pt.X}
	}

	newP := &Tetromino{
		Type:   p.Type,
		Shape:  newShape,
		PosX:   p.PosX,
		PosY:   p.PosY,
		Rotate: (p.Rotate + 1) % 4,
	}

	if e.CheckCollision(b, newP) {
		return p
	}
	return newP
}

func (e *GameEngine) Move(p *Tetromino, dx, dy int, b *Board) *Tetromino {
	newP := &Tetromino{
		Type:   p.Type,
		Shape:  p.Shape,
		PosX:   p.PosX + dx,
		PosY:   p.PosY + dy,
		Rotate: p.Rotate,
	}
	if e.CheckCollision(b, newP) {
		return p
	}
	return newP
}

func (e *GameEngine) LockPiece(b *Board, p *Tetromino) {
	for _, pt := range p.GetAbsolutePoints() {
		if pt.X >= 0 && pt.X < b.Width && pt.Y >= 0 && pt.Y < b.Height {
			b.Grid[pt.Y][pt.X] = int(p.Type) + 1
		}
	}
}

func (e *GameEngine) ClearLines(b *Board) (int, int) {
	cleared := 0
	for y := 0; y < b.Height; y++ {
		full := true
		for x := 0; x < b.Width; x++ {
			if b.Grid[y][x] == 0 {
				full = false
				break
			}
		}
		if full {
			cleared++
			for i := y; i > 0; i-- {
				for x := 0; x < b.Width; x++ {
					b.Grid[i][x] = b.Grid[i-1][x]
				}
			}
		}
	}
	return cleared, 0
}

func (e *GameEngine) UpdateScore(currentScore, linesCleared, level int) (int, int) {
	newScore := currentScore + (linesCleared * 100 * level)
	newLevel := (linesCleared / 10) + 1
	return newScore, newLevel
}
