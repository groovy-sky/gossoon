package logfilter

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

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

func ParseLevel(s string) (Level, error) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "DEBUG":
		return LevelDebug, nil
	case "INFO":
		return LevelInfo, nil
	case "WARN":
		return LevelWarn, nil
	case "ERROR":
		return LevelError, nil
	default:
		return 0, fmt.Errorf("unknown log level %q", s)
	}
}

func ParseLine(line string) (Entry, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Entry{}, errors.New("empty log line")
	}
	tsStr, rest, ok := strings.Cut(line, " ")
	if !ok {
		return Entry{}, errors.New("missing level")
	}
	ts, err := time.Parse(time.RFC3339, tsStr)
	if err != nil {
		return Entry{}, fmt.Errorf("invalid timestamp: %w", err)
	}
	rest = strings.TrimLeft(rest, " ")
	lvlStr, rest, ok := strings.Cut(rest, " ")
	if !ok {
		return Entry{}, errors.New("missing component")
	}
	lvl, err := ParseLevel(lvlStr)
	if err != nil {
		return Entry{}, err
	}
	rest = strings.TrimLeft(rest, " ")
	comp, msg, ok := strings.Cut(rest, ":")
	if !ok {
		return Entry{}, errors.New("missing ':' after component")
	}
	comp = strings.TrimSpace(comp)
	if comp == "" {
		return Entry{}, errors.New("empty component")
	}
	return Entry{
		Time:      ts,
		Level:     lvl,
		Component: comp,
		Message:   strings.TrimSpace(msg),
	}, nil
}
