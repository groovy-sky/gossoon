package rpn

import (
	"os"
	"strings"
	"testing"
)

// gossoon:layout {"dirs":["core","cmd/rpn"],"docs":[{"path":"README.md","contains":["3 4 +"]}]}

func TestREADMEContent_Step04(t *testing.T) {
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
	for _, dir := range []string{"core", "cmd/rpn"} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
	data1, err1 := os.ReadFile("README.md")
	if err1 != nil {
		t.Fatalf("read %q: %v", "README.md", err1)
	}
	for _, want := range []string{"3 4 +"} {
		if !containsPhrase(string(data1), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
