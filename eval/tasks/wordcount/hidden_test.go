package wordcount_test

import (
	"reflect"
	"testing"

	"eval/wordcount"
)

func TestWordCountHidden(t *testing.T) {
	cases := []struct {
		name string
		text string
		want map[string]int
	}{
		{"empty", "", map[string]int{}},
		{"punctuation_only", "... --- !!! ''", map[string]int{}},
		{"quoted_word", "'hello' 'world' 'hello'", map[string]int{"hello": 2, "world": 1}},
		{"contractions", "It's can't won't it's", map[string]int{"it's": 2, "can't": 1, "won't": 1}},
		{"digits_and_words", "v1 42 v1 42 42", map[string]int{"v1": 2, "42": 3}},
		{"unicode", "Café café CAFÉ naïve", map[string]int{"café": 3, "naïve": 1}},
		{"double_apostrophe", "foo''bar", map[string]int{"foo": 1, "bar": 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := wordcount.Count(tc.text)
			if got == nil {
				t.Fatal("Count() returned nil map, want non-nil")
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Count(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestTopNHidden(t *testing.T) {
	t.Run("non_positive_n", func(t *testing.T) {
		if got := wordcount.TopN("a b c", 0); len(got) != 0 {
			t.Fatalf("TopN(0) = %v, want empty", got)
		}
		if got := wordcount.TopN("a b c", -3); len(got) != 0 {
			t.Fatalf("TopN(-3) = %v, want empty", got)
		}
	})

	t.Run("n_larger_than_unique", func(t *testing.T) {
		got := wordcount.TopN("z a z", 10)
		want := []wordcount.WordFreq{{Word: "z", Count: 2}, {Word: "a", Count: 1}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("TopN() = %v, want %v", got, want)
		}
	})

	t.Run("tie_break_alphabetical", func(t *testing.T) {
		got := wordcount.TopN("delta bravo alpha charlie", 3)
		want := []wordcount.WordFreq{
			{Word: "alpha", Count: 1},
			{Word: "bravo", Count: 1},
			{Word: "charlie", Count: 1},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("TopN() = %v, want %v", got, want)
		}
	})
}
