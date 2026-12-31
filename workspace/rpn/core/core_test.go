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

func TestEvalPlus(t *testing.T) {
	res, err := Eval("3 4 +")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != 7 {
		t.Errorf("expected 7, got %d", res)
	}
}

func TestEvalMinus(t *testing.T) {
	res, err := Eval("10 3 -")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != 7 {
		t.Errorf("expected 7, got %d", res)
	}
}

func TestEvalMultiply(t *testing.T) {
	res, err := Eval("3 4 *")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != 12 {
		t.Errorf("expected 12, got %d", res)
	}
}

func TestEvalDivide(t *testing.T) {
	res, err := Eval("10 2 /")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != 5 {
		t.Errorf("expected 5, got %d", res)
	}
}

func TestEvalZeroDivision(t *testing.T) {
	_, err := Eval("10 0 /")
	if err == nil || err.Error() != "division by zero" {
		t.Errorf("expected division by zero error, got %v", err)
	}
}

func TestEvalInvalidToken(t *testing.T) {
	_, err := Eval("3 4 abc")
	if err == nil {
		t.Error("expected error for unknown token, got nil")
	}
}

func TestEvalMalformedExpression(t *testing.T) {
	_, err := Eval("3 4 + +")
	if err == nil {
		t.Error("expected error for malformed expression (too many operators), got nil")
	}
	_, err = Eval("3 4")
	if err == nil {
		t.Error("expected error for malformed expression (missing operator), got nil")
	}
}
