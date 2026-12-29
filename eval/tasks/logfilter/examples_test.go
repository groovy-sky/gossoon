package logfilter_test

import (
	"strings"
	"testing"

	"eval/logfilter"
)

func TestExampleLogFilter(t *testing.T) {
	input := strings.Join([]string{
		"2026-01-15T10:00:00Z INFO auth: user logged in",
		"2026-01-15T10:01:00Z ERROR auth: Invalid Token",
		"not a valid log line",
	}, "\n")
	entries, bad, err := logfilter.FilterReader(strings.NewReader(input), logfilter.Query{
		MinLevel:  logfilter.LevelWarn,
		Component: "auth",
		Contains:  "token",
	})
	if err != nil {
		t.Fatalf("FilterReader error: %v", err)
	}
	if bad != 1 || len(entries) != 1 || entries[0].Message != "Invalid Token" {
		t.Fatalf("got entries=%+v bad=%d", entries, bad)
	}
}
