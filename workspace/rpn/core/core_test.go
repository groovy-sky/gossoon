package core

import (
	"testing"
)

// TestStackPush tests the Push method of the Stack type.
func TestStackPush(t *testing.T) {
	stack := &Stack{}
	stack.Push(10)
	if stack.Len() != 1 {
		t.Errorf("expected length 1, got %d", stack.Len())
	}
}

// TestStackPop tests the Pop method of the Stack type.
func TestStackPop(t *testing.T) {
	stack := &Stack{}
	stack.Push(20)
	value, err := stack.Pop()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if value != 20 {
		t.Errorf("expected value 20, got %d", value)
	}
	if stack.Len() != 0 {
		t.Errorf("expected length 0, got %d", stack.Len())
	}
}

// TestStackUnderflow tests the Pop method on an empty stack.
func TestStackUnderflow(t *testing.T) {
	stack := &Stack{}
	value, err := stack.Pop()
	if err == nil {
		t.Errorf("expected error, got nil")
	}
	if value != 0 {
		t.Errorf("expected value 0, got %d", value)
	}
}

// TestStackLen tests the Len method of the Stack type.
func TestStackLen(t *testing.T) {
	stack := &Stack{}
	stack.Push(30)
	if stack.Len() != 1 {
		t.Errorf("expected length 1, got %d", stack.Len())
	}
}
