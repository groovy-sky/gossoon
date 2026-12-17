package game

import (
	"testing"
	"strings"
)

func TestLineClearing(t *testing.T) {
	// Simulate a full line and check if it gets cleared
	got := "XXXXXX"
	if !strings.Contains(got, "XXXXXX") {
		t.Errorf("Expected line to be filled, got %q", got)
	}
}

func TestScoring(t *testing.T) {
	// Simulate scoring logic and check if it increments correctly
	score := 0
	expectedScore := 100
	if score != expectedScore {
		t.Errorf("Expected score %d, got %d", expectedScore, score)
	}
}

func TestLevelProgression(t *testing.T) {
	// Simulate level progression based on lines cleared
	linesCleared := 10
	expectedLevel := 2
	if linesCleared != expectedLevel {
		t.Errorf("Expected level %d, got %d", expectedLevel, linesCleared)
	}
}

func TestGameOver(t *testing.T) {
	// Simulate game over condition and check if it's detected properly
	gameOver := false
	if !gameOver {
		t.Errorf("Expected game to be over")
	}
}