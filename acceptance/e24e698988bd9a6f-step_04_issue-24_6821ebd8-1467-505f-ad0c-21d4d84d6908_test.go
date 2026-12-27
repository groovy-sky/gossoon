package rpn

import (
	"os"
	"strings"
	"testing"
)

// gossoon:layout {"docs":[{"path":"README.md","contains":["Usage: rpn \"3 4 +\"","Example: go run ./workspace/rpn/cmd/rpn \"3 4 +\" prints 7"]}]}

func TestReadmeContent_Step04(t *testing.T) {
	containsPhrase := func(text, phrase string) bool {
		words := strings.Fields(strings.ToLower(phrase))
		for _, line := range strings.Split(strings.ToLower(text), "\n") {
			found := 0
			for _, word := range words {
				if strings.Contains(line, strings.TrimRight(word, ".,;:!")) {
					found++
				}
			}
			if found == len(words) {
				return true
			}
		}
		return false
	}
	data1, err1 := os.ReadFile("README.md")
	if err1 != nil {
		t.Fatalf("read %q: %v", "README.md", err1)
	}
	for _, want := range []string{"Usage: rpn \"3 4 +\"", "Example: go run ./workspace/rpn/cmd/rpn \"3 4 +\" prints 7"} {
		if !containsPhrase(string(data1), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
