package rpn_test

import (
	"testing"

	"eval/rpn"
)

func TestRPNHidden(t *testing.T) {
	valid := []struct {
		name string
		expr string
		want int64
	}{
		{"single", "42", 42},
		{"negative_literal", "-7 3 +", -4},
		{"complex", "5 1 2 + 4 * + 3 -", 14},
		{"div_trunc", "-7 2 /", -3},
		{"mod", "17 5 %", 2},
		{"neg_and_abs", "9 neg abs", 9},
		{"dup_mul", "6 dup *", 36},
		{"swap_sub", "2 10 swap -", 8},
		{"whitespace", "  10\t20\n+  ", 30},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			got, err := rpn.Eval(tc.expr)
			if err != nil || got != tc.want {
				t.Fatalf("Eval(%q) = (%d, %v), want (%d, nil)", tc.expr, got, err, tc.want)
			}
		})
	}

	invalid := []struct {
		name string
		expr string
	}{
		{"empty", ""},
		{"spaces_only", "   \t\n"},
		{"underflow_bin", "1 +"},
		{"underflow_unary", "neg"},
		{"underflow_swap", "1 swap"},
		{"div_zero", "5 0 /"},
		{"mod_zero", "5 0 %"},
		{"leftover_values", "1 2 3 +"},
		{"unknown_token", "1 2 foo"},
	}
	for _, tc := range invalid {
		t.Run("err_"+tc.name, func(t *testing.T) {
			if got, err := rpn.Eval(tc.expr); err == nil {
				t.Fatalf("Eval(%q) = %d, nil; want error", tc.expr, got)
			}
		})
	}
}
