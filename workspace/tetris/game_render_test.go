package tetris

import (
	"strings"
	"testing"
)

func TestRenderANSI(t *testing.T) {
	g := NewGame(1)
	output := g.Render()
	if !strings.Contains(output, "Score:") {
		t.Errorf("Render output should contain score information")
	}
	if !strings.Contains(output, "\033[H") {
		t.Errorf("Render output should contain ANSI escape codes for home position")
	}
}

func TestPauseAndRestart(t *testing.T) {
	g := NewGame(1)

	// Test Pause
	g.Pause()
	if !g.IsPaused {
		t.Errorf("Expected game to be paused")
	}
	g.Pause()
	if g.IsPaused {
		t.Errorf("Expected game to be unpaused")
	}

	// Test Restart
	g.Score = 500
	g.Restart()
	if g.Score != 0 {
		t.Errorf("Expected score to reset to 0 after restart, got %d", g.Score)
	}
}

func TestInputMove(t *testing.T) {
	g := NewGame(1)
	// Test left move
	success := g.Move(-1, 0)
	if !success {
		t.Errorf("Expected successful left move")
	}
	if g.Current.X != 2 { // Initial X is 3
		t.Errorf("Expected X to be 2, got %d", g.Current.X)
	}

	// Test right move
	success = g.Move(1, 0)
	if !success {
		t.Errorf("Expected successful right move")
	}
	if g.Current.X != 3 {
		t.Errorf("Expected X to be 3, got %d", g.Current.X)
	}
}

func TestInputRotate(t *testing.T) {
	g := NewGame(1)
	initialRotation := g.Current.Rotation
	success := g.Rotate()
	if !success {
		t.Errorf("Expected successful rotation")
	}
	if g.Current.Rotation == initialRotation {
		t.Errorf("Expected rotation index to change")
	}
}
