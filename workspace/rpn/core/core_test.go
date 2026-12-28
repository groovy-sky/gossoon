package core

import (
	"testing"
)

func TestStackPushPop(t *testing.T) {
	stack := &Stack{}

	stack.Push(10)
	stack.Push(20)

	value, err := stack.Pop()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if value != 20 {
		t.Errorf("expected 20, got %d", value)
	}

	value, err = stack.Pop()
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if value != 10 {
		t.Errorf("expected 10, got %d", value)
	}

	_, err = stack.Pop()
	if err == nil {
		t.Error("expected error on empty stack, got none")
	}
}

func TestStackLen(t *testing.T) {
	stack := &Stack{}

	stack.Push(10)
	if stack.Len() != 1 {
		t.Errorf("expected length 1, got %d", stack.Len())
	}

	stack.Push(20)
	if stack.Len() != 2 {
		t.Errorf("expected length 2, got %d", stack.Len())
	}

	stack.Pop()
	if stack.Len() != 1 {
		t.Errorf("expected length 1, got %d", stack.Len())
	}
}
