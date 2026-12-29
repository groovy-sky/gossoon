package logfilter

import (
	"errors"
	"io"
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
	return false
}

func FilterReader(r io.Reader, q Query) ([]Entry, int, error) {
	return nil, 0, errors.New("not implemented")
}
