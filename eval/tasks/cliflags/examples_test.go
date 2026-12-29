package cliflags_test

import (
	"bytes"
	"strings"
	"testing"

	"eval/cliflags"
)

func TestExampleCLIFlags(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := cliflags.Run([]string{"-trim", "-upper", "-number"}, strings.NewReader("  hello \nworld\n"), &out, &errBuf)
	if code != 0 {
		t.Fatalf("Run() = %d, stderr=%q", code, errBuf.String())
	}
	want := "1: HELLO\n2: WORLD\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}
