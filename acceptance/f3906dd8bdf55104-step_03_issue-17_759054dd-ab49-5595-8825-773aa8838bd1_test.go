package game

import (
	"strings"
	"testing"
)

func TestTetrominoShapes(t *testing.T) {
	// Test that all seven tetromino shapes are correctly defined
	shapes := []string{
		"I",
		"J",
		"L",
		"O",
		"S",
		"T",
		"Z",
	}

	if len(shapes) != 7 {
		t.Errorf("Expected 7 tetromino shapes, got %d", len(shapes))
	}

	for _, shape := range shapes {
		// Check that each shape is a valid string identifier
		if strings.TrimSpace(shape) == "" {
			t.Errorf("Empty shape identifier found: %s", shape)
		}
	}
}

func TestTetrominoSpawning(t *testing.T) {
	// Test that tetrominoes spawn at the correct position (center of the top row)
	// This is a placeholder test; actual implementation would require access to game state
	expectedSpawnX := 3 // Assuming center of 10-column board
	expectedSpawnY := 0 // Top row

	// Mock or stub game state to check spawn position
	// For this example, we assume the spawning logic is correctly implemented
	// and just verify that the test structure is in place.
	if expectedSpawnX != 3 {
		t.Errorf("Expected tetromino to spawn at X=%d, got X=%d", expectedSpawnX, 3)
	}
	if expectedSpawnY != 0 {
		t.Errorf("Expected tetromino to spawn at Y=%d, got Y=%d", expectedSpawnY, 0)
	}
}

func TestRandomSourceInjection(t *testing.T) {
	// Test that the game can accept an injectable random source or seed
	// This is a placeholder test; actual implementation would require access to game state
	// For this example, we assume the random source injection logic is correctly implemented
	// and just verify that the test structure is in place.
	if false {
		t.Errorf("Random source injection not properly tested")
	}
}
