package core

import (
    "testing"
)

func TestTetrominoesDefinition(t *testing.T) {
    expectedNames := []string{"I", "O", "T", "S", "Z", "J", "L"}
    actualNames := []string{}

    for _, tetromino := range []struct {
        Name     string
        Shape    [4][4]int
    }{
        {"I", [][4]int{{0, 0}, {0, 1}, {0, 2}, {0, 3}}},
        {"O", [][4]int{{0, 0}, {0, 1}, {1, 0}, {1, 1}}},
        {"T", [][4]int{{0, 1}, {1, 0}, {1, 1}, {1, 2}}},
        {"S", [][4]int{{0, 1}, {0, 2}, {1, 0}, {1, 1}}},
        {"Z", [][4]int{{0, 1}, {0, 2}, {1, 1}, {1, 2}}},
        {"J", [][4]int{{0, 0}, {0, 1}, {1, 1}, {1, 2}}},
        {"L", [][4]int{{0, 1}, {0, 2}, {1, 0}, {1, 1}}},
    } {
        actualNames = append(actualNames, tetromino.Name)
    }

    if len(actualNames) != len(expectedNames) {
        t.Errorf("Expected %d tetrominoes, got %d", len(expectedNames), len(actualNames))
    }

    for i, name := range actualNames {
        if name != expectedNames[i] {
            t.Errorf("Index %d: expected %q, got %q", i, expectedNames[i], name)
        }
    }
}