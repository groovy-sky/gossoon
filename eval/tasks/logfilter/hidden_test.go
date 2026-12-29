package logfilter_test

import (
	"strings"
	"testing"
	"time"

	"eval/logfilter"
)

func TestLogFilterHidden(t *testing.T) {
	t.Run("parse_line_variants", func(t *testing.T) {
		e, err := logfilter.ParseLine("2026-03-01T12:30:00Z warn db: timeout: retry=3")
		if err != nil {
			t.Fatalf("ParseLine error: %v", err)
		}
		if e.Level != logfilter.LevelWarn || e.Component != "db" || e.Message != "timeout: retry=3" {
			t.Fatalf("got %+v", e)
		}
	})

	t.Run("parse_line_errors", func(t *testing.T) {
		bad := []string{
			"",
			"bad-time INFO app: hi",
			"2026-03-01T12:30:00Z TRACE app: hi",
			"2026-03-01T12:30:00Z INFO : no component",
			"2026-03-01T12:30:00Z INFO nocolon",
		}
		for _, line := range bad {
			if _, err := logfilter.ParseLine(line); err == nil {
				t.Errorf("ParseLine(%q) succeeded, want error", line)
			}
		}
	})

	t.Run("time_window_inclusive", func(t *testing.T) {
		input := strings.Join([]string{
			"2026-03-01T10:00:00Z INFO api: first",
			"",
			"2026-03-01T11:00:00Z INFO api: second",
			"2026-03-01T12:00:00Z INFO api: third",
			"2026-03-01T13:00:00Z INFO api: fourth",
		}, "\n")
		since, _ := time.Parse(time.RFC3339, "2026-03-01T11:00:00Z")
		until, _ := time.Parse(time.RFC3339, "2026-03-01T12:00:00Z")
		got, bad, err := logfilter.FilterReader(strings.NewReader(input), logfilter.Query{
			MinLevel: logfilter.LevelDebug,
			Since:    since,
			Until:    until,
		})
		if err != nil || bad != 0 {
			t.Fatalf("err=%v bad=%d", err, bad)
		}
		if len(got) != 2 || got[0].Message != "second" || got[1].Message != "third" {
			t.Fatalf("got %+v, want second & third", got)
		}
	})

	t.Run("malformed_and_case_insensitive_contains", func(t *testing.T) {
		input := strings.Join([]string{
			"garbage 1",
			"2026-03-01T10:00:00Z DEBUG net: Connection RESET by peer",
			"2026-03-01T10:01:00Z ERROR net: Connection reset",
			"garbage 2",
		}, "\n")
		got, bad, err := logfilter.FilterReader(strings.NewReader(input), logfilter.Query{
			MinLevel: logfilter.LevelInfo,
			Contains: "RESET",
		})
		if err != nil {
			t.Fatal(err)
		}
		if bad != 2 || len(got) != 1 || got[0].Level != logfilter.LevelError {
			t.Fatalf("got=%+v bad=%d", got, bad)
		}
	})
}
