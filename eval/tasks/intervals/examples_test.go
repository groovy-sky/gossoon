package intervals_test

import (
	"reflect"
	"testing"

	"eval/intervals"
)

func TestExampleIntervals(t *testing.T) {
	got, err := intervals.Merge([]intervals.Interval{{3, 5}, {1, 3}, {7, 8}})
	want := []intervals.Interval{{1, 5}, {7, 8}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Merge() = (%v, %v), want (%v, nil)", got, err, want)
	}
	if !intervals.Contains(got, 4) || intervals.Contains(got, 6) {
		t.Fatalf("Contains returned unexpected results on %v", got)
	}
}
