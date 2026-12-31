package core

import (
	"testing"
)

func TestPush(t *testing.T) {
	s := NewStack()
	s.Push(10)
	if s.Len() != 1 {
		t.Errorf("expected length 1, got %d", s.Len())
	}
}

func TestPop(t *testing.T) {
	s := NewStack()
	s.Push(42)
	val, err := s.Pop()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != 42 {
		t.Errorf("expected 42, got %d", val)
	}
	if s.Len() != 0 {
		t.Errorf("expected length 0, got %d", s.Len())
	}
}

func TestLen(t *testing.T) {
	s := NewStack()
	if s.Len() != 0 {
		t.Errorf("expected length 0, got %d", s.Len())
	}
	s.Push(1)
	s.Push(2)
	if s.Len() != 2 {
		t.Errorf("expected length 2, got %d", s.Len())
	}
}

func TestStackUnderflow(t *testing.T) {
	s := NewStack()
	_, err := s.Pop()
	if err == nil {
		t.Error("expected error on stack underflow, got nil")
	}
}
