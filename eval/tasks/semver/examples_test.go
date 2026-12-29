package semver_test

import (
	"testing"

	"eval/semver"
)

func TestExampleSemver(t *testing.T) {
	got, err := semver.CompareStrings("1.0.0-alpha.1", "1.0.0-alpha.beta")
	if err != nil || got != -1 {
		t.Fatalf("CompareStrings = (%d, %v), want (-1, nil)", got, err)
	}
	got, err = semver.CompareStrings("1.0.0+build.1", "1.0.0+build.2")
	if err != nil || got != 0 {
		t.Fatalf("CompareStrings build metadata = (%d, %v), want (0, nil)", got, err)
	}
	if _, err := semver.Parse("v1.0.0"); err == nil {
		t.Fatal("Parse(\"v1.0.0\") succeeded, want error")
	}
}
