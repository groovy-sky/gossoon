package render

import (
	"testing"
)

func TestTerminalStateRestoration(t *testing.T) {
	term, err := term.Open(0)
	if err != nil {
		t.Fatalf("failed to open terminal: %v", err)
	}

	savedState, err := term.SaveState()
	if err != nil {
		t.Fatalf("failed to save state: %v", err)
	}

	term.RestoreState(savedState)
	if err != nil {
		t.Fatalf("failed to restore state: %v", err)
	}

	// Verify restoration by checking terminal settings again
}
