package roman

import (
	"errors"
	"fmt"
	"strings"
)

var romanTable = []struct {
	val int
	sym string
}{
	{1000, "M"},
	{900, "CM"},
	{500, "D"},
	{400, "CD"},
	{100, "C"},
	{90, "XC"},
	{50, "L"},
	{40, "XL"},
	{10, "X"},
	{9, "IX"},
	{5, "V"},
	{4, "IV"},
	{1, "I"},
}

var romanValues = map[byte]int{
	'I': 1,
	'V': 5,
	'X': 10,
	'L': 50,
	'C': 100,
	'D': 500,
	'M': 1000,
}

func ToRoman(n int) (string, error) {
	if n < 1 || n > 3999 {
		return "", fmt.Errorf("out of range: %d", n)
	}
	var b strings.Builder
	for _, entry := range romanTable {
		for n >= entry.val {
			b.WriteString(entry.sym)
			n -= entry.val
		}
	}
	return b.String(), nil
}

func FromRoman(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty roman numeral")
	}
	total := 0
	for i := 0; i < len(s); i++ {
		cur, ok := romanValues[s[i]]
		if !ok {
			return 0, fmt.Errorf("invalid roman character %q", s[i])
		}
		if i+1 < len(s) {
			next, ok := romanValues[s[i+1]]
			if !ok {
				return 0, fmt.Errorf("invalid roman character %q", s[i+1])
			}
			if cur < next {
				total -= cur
				continue
			}
		}
		total += cur
	}
	canonical, err := ToRoman(total)
	if err != nil || canonical != s {
		return 0, fmt.Errorf("non-canonical roman numeral %q", s)
	}
	return total, nil
}
