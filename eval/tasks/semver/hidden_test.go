package semver_test

import (
	"testing"

	"eval/semver"
)

func TestSemverCompareHidden(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want int
	}{
		{"equal", "1.2.3", "1.2.3", 0},
		{"major", "2.0.0", "1.9.9", 1},
		{"minor", "1.10.0", "1.2.0", 1},
		{"patch", "1.2.3", "1.2.4", -1},
		{"release_beats_pre", "1.0.0", "1.0.0-rc.1", 1},
		{"pre_numeric_order", "1.0.0-alpha.2", "1.0.0-alpha.10", -1},
		{"pre_num_less_than_alpha", "1.0.0-1", "1.0.0-alpha", -1},
		{"pre_shorter_less", "1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"pre_with_hyphen", "1.0.0-x-y-z.1", "1.0.0-x-y-z.2", -1},
		{"build_ignored", "1.0.0-alpha+001", "1.0.0-alpha+20130313", 0},
		{"zero_version", "0.0.0", "0.0.1", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := semver.CompareStrings(tc.a, tc.b)
			if err != nil {
				t.Fatalf("CompareStrings(%q, %q) error: %v", tc.a, tc.b, err)
			}
			if got != tc.want {
				t.Fatalf("CompareStrings(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestSemverInvalidHidden(t *testing.T) {
	invalid := []string{
		"", "1", "1.2", "1.2.3.4", "v1.2.3",
		"01.2.3", "1.02.3", "1.2.03",
		"1.2.3-", "1.2.3+", "1.2.3-01", "1.2.3-alpha..1", "1.2.3+build..1", "1.2.3-alpha_1",
	}
	for _, s := range invalid {
		t.Run("invalid_"+s, func(t *testing.T) {
			if v, err := semver.Parse(s); err == nil {
				t.Fatalf("Parse(%q) = %+v, nil; want error", s, v)
			}
		})
	}
}
