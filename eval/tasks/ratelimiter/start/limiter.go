package ratelimiter

import "errors"

type Limiter struct{}

func New(ratePerSec float64, burst int, clk Clock) (*Limiter, error) {
	return nil, errors.New("not implemented")
}

func (l *Limiter) Allow(key string) bool { return false }

func (l *Limiter) AllowN(key string, n int) bool { return false }

func (l *Limiter) Reset(key string) {}
