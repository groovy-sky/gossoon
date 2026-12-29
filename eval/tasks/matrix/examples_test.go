package matrix_test

import (
	"reflect"
	"testing"

	"eval/matrix"
)

func TestExampleMatrix(t *testing.T) {
	in := [][]int{{1, 2, 3}, {4, 5, 6}}
	got, err := matrix.Rotate90CW(in)
	want := [][]int{{4, 1}, {5, 2}, {6, 3}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Rotate90CW = (%v, %v), want (%v, nil)", got, err, want)
	}
}
