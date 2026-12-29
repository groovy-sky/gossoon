# Task: Generic Stack

Implement a generic LIFO stack in `stack.go` (`package stack`) using only the Go standard library.

## Required API

```go
package stack

type Stack[T any] struct { ... }

func New[T any]() *Stack[T]
func (s *Stack[T]) Push(v T)
func (s *Stack[T]) Pop() (T, bool)
func (s *Stack[T]) Peek() (T, bool)
func (s *Stack[T]) Len() int
func (s *Stack[T]) Clear()
```

## Behavior

- A zero-value `Stack[T]` must be usable without calling `New`.
- `Push` adds an element to the top of the stack.
- `Pop` removes and returns `(top, true)`, or `(zero, false)` if empty.
- `Peek` returns `(top, true)` without removing it, or `(zero, false)` if empty.
- `Len` returns the number of elements currently in the stack.
- `Clear` removes all elements so `Len()` becomes `0`.
- Popping or clearing must not retain references to popped elements (zero out vacated slots).
