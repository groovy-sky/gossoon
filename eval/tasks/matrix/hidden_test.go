package matrix_test

import (
	"reflect"
	"testing"

	"eval/matrix"
)

func TestMatrixHidden(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		for _, fn := range []func([][]int) ([][]int, error){
			matrix.Rotate90CW, matrix.Rotate90CCW, matrix.Rotate180, matrix.Transpose,
		} {
			got, err := fn(nil)
			if err != nil || len(got) != 0 {
				t.Fatalf("empty got (%v, %v), want empty, nil", got, err)
			}
		}
	})

	t.Run("single_cell", func(t *testing.T) {
		in := [][]int{{42}}
		got, err := matrix.Rotate90CW(in)
		if err != nil || !reflect.DeepEqual(got, [][]int{{42}}) {
			t.Fatalf("got (%v, %v)", got, err)
		}
		got[0][0] = 99
		if in[0][0] != 42 {
			t.Fatal("mutating output affected input")
		}
	})

	t.Run("rectangular_cw_ccw_180_transpose", func(t *testing.T) {
		in := [][]int{{1, 2, 3}, {4, 5, 6}}
		cw, err := matrix.Rotate90CW(in)
		if err != nil || !reflect.DeepEqual(cw, [][]int{{4, 1}, {5, 2}, {6, 3}}) {
			t.Fatalf("CW = (%v, %v)", cw, err)
		}
		ccw, err := matrix.Rotate90CCW(in)
		if err != nil || !reflect.DeepEqual(ccw, [][]int{{3, 6}, {2, 5}, {1, 4}}) {
			t.Fatalf("CCW = (%v, %v)", ccw, err)
		}
		r180, err := matrix.Rotate180(in)
		if err != nil || !reflect.DeepEqual(r180, [][]int{{6, 5, 4}, {3, 2, 1}}) {
			t.Fatalf("180 = (%v, %v)", r180, err)
		}
		tr, err := matrix.Transpose(in)
		if err != nil || !reflect.DeepEqual(tr, [][]int{{1, 4}, {2, 5}, {3, 6}}) {
			t.Fatalf("Transpose = (%v, %v)", tr, err)
		}
	})

	t.Run("four_rotations_identity", func(t *testing.T) {
		orig := [][]int{{1, 2}, {3, 4}, {5, 6}}
		cur := orig
		var err error
		for i := 0; i < 4; i++ {
			cur, err = matrix.Rotate90CW(cur)
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
		}
		if !reflect.DeepEqual(cur, orig) {
			t.Fatalf("after 4x CW got %v, want %v", cur, orig)
		}
	})

	t.Run("ragged_and_empty_rows_error", func(t *testing.T) {
		for _, bad := range [][][]int{
			{{1, 2}, {3}},
			{{}, {}},
		} {
			if _, err := matrix.Rotate90CW(bad); err == nil {
				t.Fatalf("Rotate90CW(%v) succeeded, want error", bad)
			}
			if _, err := matrix.Transpose(bad); err == nil {
				t.Fatalf("Transpose(%v) succeeded, want error", bad)
			}
		}
	})
}
