package matrix

import (
	"errors"
	"fmt"
)

func dims(m [][]int) (int, int, error) {
	rows := len(m)
	if rows == 0 {
		return 0, 0, nil
	}
	cols := len(m[0])
	if cols == 0 {
		return 0, 0, errors.New("matrix has empty rows")
	}
	for i := 1; i < rows; i++ {
		if len(m[i]) != cols {
			return 0, 0, fmt.Errorf("ragged matrix: row %d has len %d, want %d", i, len(m[i]), cols)
		}
	}
	return rows, cols, nil
}

func alloc(rows, cols int) [][]int {
	out := make([][]int, rows)
	for r := range out {
		out[r] = make([]int, cols)
	}
	return out
}

func Rotate90CW(m [][]int) ([][]int, error) {
	rows, cols, err := dims(m)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return [][]int{}, nil
	}
	out := alloc(cols, rows)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			out[c][rows-1-r] = m[r][c]
		}
	}
	return out, nil
}

func Rotate90CCW(m [][]int) ([][]int, error) {
	rows, cols, err := dims(m)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return [][]int{}, nil
	}
	out := alloc(cols, rows)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			out[cols-1-c][r] = m[r][c]
		}
	}
	return out, nil
}

func Rotate180(m [][]int) ([][]int, error) {
	rows, cols, err := dims(m)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return [][]int{}, nil
	}
	out := alloc(rows, cols)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			out[rows-1-r][cols-1-c] = m[r][c]
		}
	}
	return out, nil
}

func Transpose(m [][]int) ([][]int, error) {
	rows, cols, err := dims(m)
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return [][]int{}, nil
	}
	out := alloc(cols, rows)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			out[c][r] = m[r][c]
		}
	}
	return out, nil
}
