package tetris

// Shape represents a single piece of a tetromino.
type Shape struct {
	X, Y int
}

// Tetromino defines the shape of a piece as a set of relative coordinates.
type Tetromino struct {
	ID     int
	Shapes [][]Shape // Different rotations
}

// Standard Tetrominoes
var (
	I = Tetromino{
		ID: 1,
		Shapes: [][]Shape{
			{{0, 0}, {1, 0}, {2, 0}, {3, 0}},
			{{0, 0}, {0, 1}, {0, 2}, {0, 3}},
			{{0, 0}, {-1, 0}, {-2, 0}, {-3, 0}},
			{{0, 0}, {0, -1}, {0, -2}, {0, -3}},
		},
	}
	J = Tetromino{
		ID: 2,
		Shapes: [][]Shape{
			{{0, 0}, {1, 0}, {1, 1}, {1, 2}},
			{{0, 0}, {0, 1}, {-1, 1}, {-2, 1}},
			{{0, 0}, {-1, 0}, {-1, -1}, {-1, -2}},
			{{0, 0}, {0, -1}, {1, -1}, {2, -1}},
		},
	}
	L = Tetromino{
		ID: 3,
		Shapes: [][]Shape{
			{{0, 0}, {2, 0}, {2, 1}, {2, 2}},
			{{0, 0}, {0, -2}, {1, -2}, {2, -2}},
			{{0, 0}, {0, -1}, {0, -2}, {-2, -2}},
			{{0, 0}, {0, 2}, {-1, 2}, {-2, 2}},
		},
	}
	O = Tetromino{
		ID: 4,
		Shapes: [][]Shape{
			{{0, 0}, {1, 0}, {0, 1}, {1, 1}},
		},
	}
	S = Tetromino{
		ID: 5,
		Shapes: [][]Shape{
			{{0, 0}, {1, 0}, {1, 1}, {2, 1}},
			{{0, 0}, {0, 1}, {-1, 1}, {-1, 2}},
			{{0, 0}, {-1, 0}, {0, 1}, {1, 1}},
			{{0, 0}, {0, -1}, {1, -1}, {1, -2}},
		},
	}
	T = Tetromino{
		ID: 6,
		Shapes: [][]Shape{
			{{0, 0}, {1, 0}, {2, 0}, {1, 1}},
			{{0, 0}, {0, 1}, {0, 2}, {1, 1}},
			{{0, 0}, {-1, 0}, {-2, 0}, {-1, -1}},
			{{0, 0}, {0, -1}, {0, -2}, {-1, -1}},
		},
	}
	Z = Tetromino{
		ID: 7,
		Shapes: [][]Shape{
			{{0, 0}, {-1, 0}, {-1, 1}, {0, 1}},
			{{0, 0}, {0, 1}, {1, 1}, {1, 2}},
			{{0, 0}, {1, 0}, {1, -1}, {2, -1}},
			{{0, 0}, {0, -1}, {-1, -1}, {-1, -2}},
		},
	}

	AllTetrominoes = []Tetromino{I, J, L, O, S, T, Z}
)
