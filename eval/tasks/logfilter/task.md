# Task: Multi-File Structured Log Filter

Implement a structured log line parser and filter across `entry.go` and `filter.go` (`package logfilter`) using only the Go standard library.

## Required API

```go
package logfilter

type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

type Entry struct {
	Time      time.Time
	Level     Level
	Component string
	Message   string
}

type Query struct {
	MinLevel  Level
	Component string    // if non-empty, exact match
	Contains  string    // if non-empty, case-insensitive substring match on Message
	Since     time.Time // if non-zero, Entry.Time must be >= Since
	Until     time.Time // if non-zero, Entry.Time must be <= Until
}

func ParseLevel(s string) (Level, error)
func ParseLine(line string) (Entry, error)
func Matches(e Entry, q Query) bool
func FilterReader(r io.Reader, q Query) ([]Entry, int, error)
```

## Behavior

- Log line format: `<RFC3339-timestamp> <LEVEL> <component>: <message>`
  - Example: `2026-01-15T10:00:00Z ERROR auth: invalid token`
  - `<LEVEL>` is case-insensitive: `DEBUG`, `INFO`, `WARN`, `ERROR`.
  - `<component>` must be non-empty and ends at the first `:` after the level; `<message>` is the rest of the line after `:` with leading space trimmed (`strings.TrimSpace`).
  - `ParseLine` returns a non-nil error if the timestamp is not valid RFC3339, level is unknown, or component is missing/empty.
- `Matches(e, q)` returns `true` iff:
  - `e.Level >= q.MinLevel`
  - `q.Component == "" || e.Component == q.Component`
  - `q.Contains == ""` or `e.Message` contains `q.Contains` case-insensitively
  - `q.Since.IsZero() || !e.Time.Before(q.Since)`
  - `q.Until.IsZero() || !e.Time.After(q.Until)`
- `FilterReader(r, q)` scans lines from `r`, skips blank lines (whitespace-only), parses each non-blank line with `ParseLine`:
  - Malformed lines are NOT fatal; increment the returned `malformed int` count and continue.
  - Matching entries are returned in input order.
  - Only I/O errors from reading `r` return a non-nil `error`.
