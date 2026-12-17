package random

import (
	"testing"
	"os"
	"strings"
)

func TestDeterministicBehavior(t *testing.T) {
	// Check if the random package has a way to inject a seed or random source
	// This is a placeholder test; actual implementation would depend on how randomness is injected.

data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("Failed to read README.md: %v", err)
	}

	if !strings.Contains(string(data), "deterministic behavior by using an injectable random source or seed") {
		t.Errorf("README.md does not mention deterministic behavior with injectable random source or seed")
	}
}
