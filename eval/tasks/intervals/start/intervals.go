package intervals

import "errors"

type Interval struct {
	Start int
	End   int
}

func Merge(in []Interval) ([]Interval, error) {
	return nil, errors.New("not implemented")
}

func Insert(existing []Interval, added Interval) ([]Interval, error) {
	return nil, errors.New("not implemented")
}

func Contains(merged []Interval, point int) bool {
	return false
}
