package scoring

import (
	"testing"
)

func TestLineClearing(t *testing.T) {
	s := NewScoring(10, 20)
	if s.LinesCleared() != 0 {
		t.Fatalf("initial lines cleared should be 0, got %d", s.LinesCleared())
	}
	s.IncrementLinesCleared(4)
	if s.LinesCleared() != 4 {
		t.Fatalf("lines cleared should be 4, got %d", s.LinesCleared())
	}
}

func TestScoreCalculation(t *testing.T) {
	s := NewScoring(10, 20)
	s.IncrementLinesCleared(1)
	if s.Score() != 100 {
		t.Fatalf("score should be 100 for 1 line cleared, got %d", s.Score())
	}
	s.IncrementLinesCleared(3)
	if s.Score() != 500 {
		t.Fatalf("score should be 500 for 4 lines cleared, got %d", s.Score())
	}
}

func TestLevelProgression(t *testing.T) {
	s := NewScoring(10, 20)
	if s.Level() != 1 {
		t.Fatalf("initial level should be 1, got %d", s.Level())
	}
	s.IncrementLinesCleared(10)
	if s.Level() != 2 {
		t.Fatalf("level should be 2 after 10 lines cleared, got %d", s.Level())
	}
}

func TestResetScoring(t *testing.T) {
	s := NewScoring(10, 20)
	s.IncrementLinesCleared(5)
	s.Reset()
	if s.LinesCleared() != 0 {
		t.Fatalf("lines cleared should reset to 0, got %d", s.LinesCleared())
	}
	if s.Score() != 0 {
		t.Fatalf("score should reset to 0, got %d", s.Score())
	}
	if s.Level() != 1 {
		t.Fatalf("level should reset to 1, got %d", s.Level())
	}
}
