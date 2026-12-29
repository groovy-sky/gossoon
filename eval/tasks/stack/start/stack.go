package stack

type Stack[T any] struct{}

func New[T any]() *Stack[T] { return &Stack[T]{} }

func (s *Stack[T]) Push(v T) {}

func (s *Stack[T]) Pop() (T, bool) {
	var zero T
	return zero, false
}

func (s *Stack[T]) Peek() (T, bool) {
	var zero T
	return zero, false
}

func (s *Stack[T]) Len() int { return 0 }

func (s *Stack[T]) Clear() {}
