package logfilter

import (
	"bufio"
	"io"
	"strings"
	"time"
)

type Query struct {
	MinLevel  Level
	Component string
	Contains  string
	Since     time.Time
	Until     time.Time
}

func Matches(e Entry, q Query) bool {
	if e.Level < q.MinLevel {
		return false
	}
	if q.Component != "" && e.Component != q.Component {
		return false
	}
	if q.Contains != "" && !strings.Contains(strings.ToLower(e.Message), strings.ToLower(q.Contains)) {
		return false
	}
	if !q.Since.IsZero() && e.Time.Before(q.Since) {
		return false
	}
	if !q.Until.IsZero() && e.Time.After(q.Until) {
		return false
	}
	return true
}

func FilterReader(r io.Reader, q Query) ([]Entry, int, error) {
	var out []Entry
	malformed := 0
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		e, err := ParseLine(line)
		if err != nil {
			malformed++
			continue
		}
		if Matches(e, q) {
			out = append(out, e)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, malformed, err
	}
	return out, malformed, nil
}
