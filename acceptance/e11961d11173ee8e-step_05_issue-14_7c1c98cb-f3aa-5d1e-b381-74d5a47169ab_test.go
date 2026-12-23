package scoring

import (
	"testing"
)

func TestLineClearing(t *testing.T) {
	b := NewBoard(10, 20)
	for i := 0; i < 10; i++ {
		b.Set(i, 19, true)
	}
	sc := NewScoring(b)
	if !sc.ClearLines() {
		t.Fatalf("expected line clear, got none")
	}
	if sc.LinesCleared() != 1 {
		t.Fatalf("expected 1 cleared line, got %d", sc.LinesCleared())
	}
}

func TestScoring(t *testing.T) {
	b := NewBoard(10, 20)
	for i := 0; i < 10; i++ {
		b.Set(i, 19, true)
	}
	sc := NewScoring(b)
	sc.ClearLines()
	if sc.Score() != 100 {
		t.Fatalf("expected score 100, got %d", sc.Score())
	}
}

func TestLevelProgression(t *testing.T) {
	b := NewBoard(10, 20)
	sc := NewScoring(b)
	for i := 0; i < 10; i++ {
		sc.ClearLines()
	}
	if sc.Level() != 2 {
		t.Fatalf("expected level 2, got %d", sc.Level())
	}
}
