package ratelimiter

import "time"

type Clock interface {
	Now() time.Time
}

type FakeClock struct{}

func NewFakeClock(start time.Time) *FakeClock { return &FakeClock{} }

func (c *FakeClock) Now() time.Time { return time.Time{} }

func (c *FakeClock) Advance(d time.Duration) {}
