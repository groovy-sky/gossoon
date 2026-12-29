package wordcount

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

type WordFreq struct {
	Word  string
	Count int
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func Count(text string) map[string]int {
	counts := make(map[string]int)
	runes := []rune(text)
	var buf []rune
	flush := func() {
		if len(buf) > 0 {
			counts[strings.ToLower(string(buf))]++
			buf = buf[:0]
		}
	}
	for i, r := range runes {
		if isWordRune(r) {
			buf = append(buf, r)
			continue
		}
		if r == '\'' && len(buf) > 0 && i+1 < len(runes) && isWordRune(runes[i+1]) {
			buf = append(buf, r)
			continue
		}
		flush()
	}
	flush()
	return counts
}

func TopN(text string, n int) []WordFreq {
	if n <= 0 {
		return []WordFreq{}
	}
	counts := Count(text)
	out := make([]WordFreq, 0, len(counts))
	for w, c := range counts {
		out = append(out, WordFreq{Word: w, Count: c})
	}
	slices.SortFunc(out, func(a, b WordFreq) int {
		if d := cmp.Compare(b.Count, a.Count); d != 0 {
			return d
		}
		return cmp.Compare(a.Word, b.Word)
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
