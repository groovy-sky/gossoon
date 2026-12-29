package wordcount_test

import (
	"reflect"
	"testing"

	"eval/wordcount"
)

func TestExampleWordCount(t *testing.T) {
	got := wordcount.Count("Go, go! Don't stop.")
	want := map[string]int{"go": 2, "don't": 1, "stop": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Count() = %v, want %v", got, want)
	}
	top := wordcount.TopN("b a b c a", 2)
	wantTop := []wordcount.WordFreq{{Word: "a", Count: 2}, {Word: "b", Count: 2}}
	if !reflect.DeepEqual(top, wantTop) {
		t.Fatalf("TopN() = %v, want %v", top, wantTop)
	}
}
