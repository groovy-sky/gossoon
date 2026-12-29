package roman_test

import (
	"testing"

	"eval/roman"
)

func TestToRomanHidden(t *testing.T) {
	valid := []struct {
		n    int
		want string
	}{
		{1, "I"},
		{4, "IV"},
		{9, "IX"},
		{58, "LVIII"},
		{444, "CDXLIV"},
		{999, "CMXCIX"},
		{2026, "MMXXVI"},
		{3999, "MMMCMXCIX"},
	}
	for _, tc := range valid {
		t.Run(tc.want, func(t *testing.T) {
			got, err := roman.ToRoman(tc.n)
			if err != nil || got != tc.want {
				t.Fatalf("ToRoman(%d) = (%q, %v), want (%q, nil)", tc.n, got, err, tc.want)
			}
		})
	}
	for _, bad := range []int{-5, 0, 4000, 10000} {
		t.Run("invalid_range", func(t *testing.T) {
			if _, err := roman.ToRoman(bad); err == nil {
				t.Fatalf("ToRoman(%d) succeeded, want error", bad)
			}
		})
	}
}

func TestFromRomanHidden(t *testing.T) {
	t.Run("roundtrip_all", func(t *testing.T) {
		for n := 1; n <= 3999; n++ {
			s, err := roman.ToRoman(n)
			if err != nil {
				t.Fatalf("ToRoman(%d) error: %v", n, err)
			}
			got, err := roman.FromRoman(s)
			if err != nil || got != n {
				t.Fatalf("FromRoman(%q) = (%d, %v), want (%d, nil)", s, got, err, n)
			}
		}
	})

	invalid := []string{"", "iv", "IIII", "VV", "IC", "XM", "IIV", "VX", "MMMM", "ABC", " I "}
	for _, s := range invalid {
		t.Run("invalid_"+s, func(t *testing.T) {
			if got, err := roman.FromRoman(s); err == nil {
				t.Fatalf("FromRoman(%q) = %d, nil; want error", s, got)
			}
		})
	}
}
