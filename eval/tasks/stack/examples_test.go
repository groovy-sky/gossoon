package stack_test

import (
	"testing"

	"eval/stack"
)

func TestExampleStackBasic(t *testing.T) {
	s := stack.New[int]()
	s.Push(10)
	s.Push(20)
	if got := s.Len(); got != 2 {
		t.Fatalf("Len() = %d, want 2", got)
	}
	if v, ok := s.Peek(); !ok || v != 20 {
		t.Fatalf("Peek() = (%d, %v), want (20, true)", v, ok)
	}
	if v, ok := s.Pop(); !ok || v != 20 {
		t.Fatalf("Pop() = (%d, %v), want (20, true)", v, ok)
	}
	if v, ok := s.Pop(); !ok || v != 10 {
		t.Fatalf("Pop() = (%d, %v), want (10, true)", v, ok)
	}
	if _, ok := s.Pop(); ok {
		t.Fatal("Pop() on empty stack returned ok=true")
	}
}
