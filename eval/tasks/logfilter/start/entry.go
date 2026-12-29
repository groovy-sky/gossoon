package logfilter

import (
	"errors"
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
	return 0, errors.New("not implemented")
}

func ParseLine(line string) (Entry, error) {
	return Entry{}, errors.New("not implemented")
}
