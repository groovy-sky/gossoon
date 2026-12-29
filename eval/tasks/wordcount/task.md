# Task: Word Count

Implement word frequency counting in `wordcount.go` (`package wordcount`) using only the Go standard library.

## Required API

```go
package wordcount

type WordFreq struct {
	Word  string
	Count int
}

func Count(text string) map[string]int
func TopN(text string, n int) []WordFreq
```

## Behavior

- Words are contiguous sequences of Unicode letters or digits (`unicode.IsLetter(r) || unicode.IsDigit(r)`), plus internal apostrophes `'` when surrounded on both sides by a letter or digit (for example `don't` is one word, `'hello'` is `hello`).
- Words are normalized to lowercase (`strings.ToLower`).
- `Count` returns a non-nil map of normalized word -> count (empty map if there are no words).
- `TopN(text, n)` returns up to `n` most frequent words sorted by `Count` descending, breaking ties by `Word` ascending (lexicographical). If `n <= 0`, return an empty slice.

## Examples

- `Count("Go, go! Don't stop.")` -> `map[string]int{"go": 2, "don't": 1, "stop": 1}`
- `TopN("b a b c a", 2)` -> `[]WordFreq{{Word: "a", Count: 2}, {Word: "b", Count: 2}}`
