package stack_test

import (
	"testing"

	"eval/stack"
)

func TestStackHidden(t *testing.T) {
	t.Run("zero_value_usable", func(t *testing.T) {
		var s stack.Stack[string]
		if s.Len() != 0 {
			t.Fatalf("Len() = %d, want 0", s.Len())
		}
		if v, ok := s.Peek(); ok || v != "" {
			t.Fatalf("Peek() = (%q, %v), want (\"\", false)", v, ok)
		}
		s.Push("a")
		s.Push("b")
		if v, ok := s.Pop(); !ok || v != "b" {
			t.Fatalf("Pop() = (%q, %v), want (\"b\", true)", v, ok)
		}
	})

	t.Run("lifo_order_many", func(t *testing.T) {
		s := stack.New[int]()
		for i := 1; i <= 50; i++ {
			s.Push(i)
		}
		if s.Len() != 50 {
			t.Fatalf("Len() = %d, want 50", s.Len())
		}
		for i := 50; i >= 1; i-- {
			v, ok := s.Pop()
			if !ok || v != i {
				t.Fatalf("Pop() = (%d, %v), want (%d, true)", v, ok, i)
			}
		}
		if s.Len() != 0 {
			t.Fatalf("Len() after drain = %d, want 0", s.Len())
		}
	})

	t.Run("peek_does_not_remove", func(t *testing.T) {
		s := stack.New[int]()
		s.Push(7)
		for i := 0; i < 3; i++ {
			if v, ok := s.Peek(); !ok || v != 7 {
				t.Fatalf("Peek() = (%d, %v), want (7, true)", v, ok)
			}
		}
		if s.Len() != 1 {
			t.Fatalf("Len() = %d, want 1", s.Len())
		}
	})

	t.Run("clear_and_reuse", func(t *testing.T) {
		s := stack.New[int]()
		s.Push(1)
		s.Push(2)
		s.Push(3)
		s.Clear()
		if s.Len() != 0 {
			t.Fatalf("Len() after Clear = %d, want 0", s.Len())
		}
		if _, ok := s.Pop(); ok {
			t.Fatal("Pop() after Clear returned ok=true")
		}
		s.Push(99)
		if v, ok := s.Pop(); !ok || v != 99 {
			t.Fatalf("Pop() after reuse = (%d, %v), want (99, true)", v, ok)
		}
	})

	t.Run("struct_type", func(t *testing.T) {
		type pair struct {
			k string
			v int
		}
		s := stack.New[pair]()
		s.Push(pair{"x", 1})
		s.Push(pair{"y", 2})
		v, ok := s.Pop()
		if !ok || v != (pair{"y", 2}) {
			t.Fatalf("Pop() = (%+v, %v), want ({y 2}, true)", v, ok)
		}
	})

	t.Run("empty_pop_returns_zero", func(t *testing.T) {
		s := stack.New[*int]()
		n := 5
		s.Push(&n)
		_, _ = s.Pop()
		v, ok := s.Pop()
		if ok || v != nil {
			t.Fatalf("Pop() on empty pointer stack = (%v, %v), want (nil, false)", v, ok)
		}
	})
}
