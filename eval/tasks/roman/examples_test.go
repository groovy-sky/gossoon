package roman_test

import (
	"testing"

	"eval/roman"
)

func TestExampleRoman(t *testing.T) {
	got, err := roman.ToRoman(1994)
	if err != nil || got != "MCMXCIV" {
		t.Fatalf("ToRoman(1994) = (%q, %v), want (\"MCMXCIV\", nil)", got, err)
	}
	n, err := roman.FromRoman("XLII")
	if err != nil || n != 42 {
		t.Fatalf("FromRoman(\"XLII\") = (%d, %v), want (42, nil)", n, err)
	}
	if _, err := roman.FromRoman("IIII"); err == nil {
		t.Fatal("FromRoman(\"IIII\") succeeded, want error")
	}
}
