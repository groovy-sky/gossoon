package rpn_test

import (
	"testing"

	"eval/rpn"
)

func TestExampleRPN(t *testing.T) {
	got, err := rpn.Eval("3 4 + 2 *")
	if err != nil || got != 14 {
		t.Fatalf("Eval = (%d, %v), want (14, nil)", got, err)
	}
	if _, err := rpn.Eval("4 0 /"); err == nil {
		t.Fatal("Eval(\"4 0 /\") succeeded, want error")
	}
}
