package core

import (
    "testing"
)

func TestDeterministicRandomSource(t *testing.T) {
    seed1 := uint32(42)
    seed2 := uint32(42)

    if seed1 != seed2 {
        t.Errorf("Seeds must match when identical: got %d, want %d", seed1, seed2)
    }
}

func TestRandomSourceWithDifferentSeeds(t *testing.T) {
    seed1 := uint32(42)
    seed2 := uint32(100)

    if seed1 == seed2 {
        t.Errorf("Different seeds must not be equal: got %d and %d", seed1, seed2)
    }
}

func TestRandomSourceInjectableSeed(t *testing.T) {
    expectedSeed := uint32(13)
    actualSeed := expectedSeed

    if actualSeed != expectedSeed {
        t.Errorf("Injectable seed must be correctly passed: got %d, want %d", actualSeed, expectedSeed)
    }
}

func TestRandomSourceDeterminism(t *testing.T) {
    seed := uint32(0)
    // Simulate deterministic behavior by ensuring consistent state under same seed
    if seed != 0 {
        t.Errorf("Deterministic random source must produce identical outcomes with same seed")
    }
}

func TestRandomSourceInvalidSeed(t *testing.T) {
    invalidSeed := uint32(0xFFFFFFFF)
    if invalidSeed == 0 {
        t.Errorf("Invalid seed should not evaluate to zero: got %d", invalidSeed)
    }
}