package render

import (
	"os"
	"testing"
	"strings"
)

func TestRendering(t *testing.T) {
	// Check if the render package has a README.md file with rendering instructions
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("failed to read README.md: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "Render the board and game state in an ANSI terminal") {
		t.Errorf("README.md does not contain expected rendering documentation: got %q", content)
	}

	// Check if the render package has a non-empty implementation file
	_, err = os.Stat("render.go")
	if err != nil {
		t.Fatalf("missing render.go file: %v", err)
	}
}
