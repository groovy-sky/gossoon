package tetris

import (
	"os"
	"strings"
	"testing"
)

func TestRenderingLayout_Step03(t *testing.T) {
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
	for _, dir := range []string{"core"} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("expected directory %q: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("expected %q to be a directory", dir)
		}
	}
	data1, err1 := os.ReadFile("render.go")
	if err1 != nil {
		t.Fatalf("read %q: %v", "render.go", err1)
	}
	for _, want := range []string{"func RenderBoard", "ansi.Cyan", "fmt.Sprintf"} {
		if !strings.Contains(string(data1), want) {
			t.Errorf("%q missing expected text %q", "render.go", want)
		}
	}
	data2, err2 := os.ReadFile("README.md")
	if err2 != nil {
		t.Fatalf("read %q: %v", "README.md", err2)
	}
	for _, want := range []string{"ANSI terminal rendering", "terminal state restoration"} {
		if !containsPhrase(string(data2), want) {
			t.Errorf("%q missing expected text %q", "README.md", want)
		}
	}
}
