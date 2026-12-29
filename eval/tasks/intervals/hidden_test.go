package intervals_test

import (
	"reflect"
	"testing"

	"eval/intervals"
)

func TestIntervalsHidden(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		got, err := intervals.Merge(nil)
		if err != nil || len(got) != 0 {
			t.Fatalf("Merge(nil) = (%v, %v), want empty, nil", got, err)
		}
	})

	t.Run("does_not_mutate_input", func(t *testing.T) {
		in := []intervals.Interval{{10, 12}, {1, 4}, {3, 5}}
		orig := append([]intervals.Interval(nil), in...)
		got, err := intervals.Merge(in)
		if err != nil {
			t.Fatalf("Merge error: %v", err)
		}
		if !reflect.DeepEqual(in, orig) {
			t.Fatalf("input mutated: got %v, want %v", in, orig)
		}
		want := []intervals.Interval{{1, 5}, {10, 12}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Merge = %v, want %v", got, want)
		}
	})

	t.Run("nested_and_negative", func(t *testing.T) {
		got, err := intervals.Merge([]intervals.Interval{{-10, 10}, {-5, 2}, {0, 0}, {10, 15}})
		want := []intervals.Interval{{-10, 15}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Merge = (%v, %v), want (%v, nil)", got, err, want)
		}
	})

	t.Run("invalid_interval_error", func(t *testing.T) {
		if _, err := intervals.Merge([]intervals.Interval{{1, 2}, {5, 4}}); err == nil {
			t.Fatal("Merge with Start>End succeeded, want error")
		}
		if _, err := intervals.Insert([]intervals.Interval{{1, 2}}, intervals.Interval{4, 3}); err == nil {
			t.Fatal("Insert with Start>End succeeded, want error")
		}
	})

	t.Run("insert_bridges_multiple", func(t *testing.T) {
		existing := []intervals.Interval{{1, 2}, {4, 5}, {7, 8}, {12, 15}}
		got, err := intervals.Insert(existing, intervals.Interval{2, 9})
		want := []intervals.Interval{{1, 9}, {12, 15}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Insert = (%v, %v), want (%v, nil)", got, err, want)
		}
	})

	t.Run("contains_boundaries", func(t *testing.T) {
		merged := []intervals.Interval{{-5, -5}, {0, 3}, {10, 20}}
		for _, p := range []int{-5, 0, 2, 3, 10, 20} {
			if !intervals.Contains(merged, p) {
				t.Errorf("Contains(%d) = false, want true", p)
			}
		}
		for _, p := range []int{-6, -4, -1, 4, 9, 21} {
			if intervals.Contains(merged, p) {
				t.Errorf("Contains(%d) = true, want false", p)
			}
		}
	})
}
