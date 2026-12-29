package cliflags_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"eval/cliflags"
)

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestCLIFlagsHidden(t *testing.T) {
	t.Run("positional_args_with_prefix_and_limit", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := cliflags.Run([]string{"-prefix", "> ", "-limit", "2", "one", "two", "three"}, nil, &out, &errBuf)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, errBuf.String())
		}
		if got, want := out.String(), "> one\n> two\n"; got != want {
			t.Fatalf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("order_of_transforms", func(t *testing.T) {
		in := []string{"  abc  ", " def "}
		orig := append([]string(nil), in...)
		got := cliflags.TransformLines(in, cliflags.Options{
			Trim: true, Upper: true, Prefix: "[*] ", Number: true,
		})
		if !reflect.DeepEqual(in, orig) {
			t.Fatal("input slice was mutated")
		}
		want := []string{"1: [*] ABC", "2: [*] DEF"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("TransformLines = %v, want %v", got, want)
		}
	})

	t.Run("unknown_flag_returns_2", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := cliflags.Run([]string{"-nope"}, strings.NewReader("a\n"), &out, &errBuf)
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		if errBuf.Len() == 0 {
			t.Fatal("expected error message on stderr")
		}
	})

	t.Run("negative_limit_returns_2", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := cliflags.Run([]string{"-limit", "-1", "a"}, nil, &out, &errBuf)
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
	})

	t.Run("stdin_read_error_returns_1", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := cliflags.Run(nil, failingReader{}, &out, &errBuf)
		if code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if errBuf.Len() == 0 {
			t.Fatal("expected error message on stderr")
		}
	})

	t.Run("empty_stdin", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := cliflags.Run(nil, strings.NewReader(""), &out, &errBuf)
		if code != 0 || out.Len() != 0 {
			t.Fatalf("code=%d stdout=%q", code, out.String())
		}
	})
}
