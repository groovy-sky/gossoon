# Task: Matrix Rotate & Transpose

Implement matrix rotation and transposition in `matrix.go` (`package matrix`) using only the Go standard library.

## Required API

```go
package matrix

func Rotate90CW(m [][]int) ([][]int, error)
func Rotate90CCW(m [][]int) ([][]int, error)
func Rotate180(m [][]int) ([][]int, error)
func Transpose(m [][]int) ([][]int, error)
```

## Behavior

- A valid matrix is rectangular: either empty (`len(m) == 0`), or every row has the same length `cols > 0`.
- Return a non-nil error if the matrix is ragged (rows have different lengths) or has rows with length 0 (`len(m) > 0 && len(m[0]) == 0`).
- All functions must work on both square and non-square (`R x C`) rectangular matrices:
  - `Rotate90CW`: `R x C` -> `C x R`, clockwise by 90 degrees.
  - `Rotate90CCW`: `R x C` -> `C x R`, counter-clockwise by 90 degrees.
  - `Rotate180`: `R x C` -> `R x C`, rotated 180 degrees.
  - `Transpose`: `R x C` -> `C x R`, `out[c][r] = m[r][c]`.
- None of the functions may mutate the input slice or share row backing arrays with `m`.
- For an empty matrix (`len(m) == 0`), return an empty `[][]int{}` and `nil` error.

## Example

```text
Input:          Rotate90CW:     Rotate90CCW:    Transpose:
1 2 3           4 1             3 6             1 4
4 5 6           5 2             2 5             2 5
                6 3             1 4             3 6
```
