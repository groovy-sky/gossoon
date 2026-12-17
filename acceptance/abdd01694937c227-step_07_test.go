package game

import (
	"math/rand"
	"testing"
)

func TestDeterministicBehavior(t *testing.T) {
	// Seed the random number generator with a fixed value for deterministic behavior
	rand.Seed(12345)

	// Simulate a scenario where randomness is used (e.g., tetromino selection)
	tetrominoes := []string{"I", "O", "T", "S", "Z", "J", "L"}
	randomIndex := rand.Intn(len(tetrominoes))
	selectedTetromino := tetrominoes[randomIndex]

	// Expected result based on the fixed seed
	expectedTetromino := "I"

	if selectedTetromino != expectedTetromino {
		t.Errorf("Expected %s, but got %s", expectedTetromino, selectedTetromino)
	}
}

func TestRandomSeedInitialization(t *testing.T) {
	// Ensure that the random seed is initialized properly
	originalSeed := rand.Seed(12345)

	// Re-seed with the same value and check if it's consistent
	rand.Seed(12345)
	if rand.Intn(10) != 7 {
		t.Errorf("Random number generation is not deterministic with fixed seed")
	}
}
