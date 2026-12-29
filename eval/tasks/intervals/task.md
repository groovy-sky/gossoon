# Task: Interval Merge

Implement closed integer interval merging and insertion in `intervals.go` (`package intervals`) using only the Go standard library.

## Required API

```go
package intervals

type Interval struct {
	Start int
	End   int
}

func Merge(in []Interval) ([]Interval, error)
func Insert(existing []Interval, added Interval) ([]Interval, error)
func Contains(merged []Interval, point int) bool
```

## Behavior

- Every `Interval` must satisfy `Start <= End`. If any input interval has `Start > End`, `Merge` and `Insert` return a non-nil error.
- `Merge(in)` returns a new slice of disjoint, sorted (ascending by `Start`) intervals covering the exact union of `in`. Overlapping or touching intervals (`a.End >= b.Start`) are merged into one. Must not mutate `in`. Returns an empty slice (not error) for empty input.
- `Insert(existing, added)` validates `added` and `existing` and returns the merged result of inserting `added` into `existing`. Must not mutate `existing`.
- `Contains(merged, point)` reports whether `point` lies within any interval (`Start <= point && point <= End`) of a sorted, disjoint slice `merged`.

## Examples

- `Merge([]Interval{{3, 5}, {1, 3}, {7, 8}})` -> `[]Interval{{1, 5}, {7, 8}}, nil`
- `Insert([]Interval{{1, 2}, {6, 9}}, Interval{2, 5})` -> `[]Interval{{1, 5}, {6, 9}}, nil`
