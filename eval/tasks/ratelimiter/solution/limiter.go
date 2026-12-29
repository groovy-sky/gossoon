package ratelimiter

import (
	"fmt"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

type Limiter struct {
	rate    float64
	burst   float64
	clk     Clock
	mu      sync.Mutex
	buckets map[string]*bucket
}

func New(ratePerSec float64, burst int, clk Clock) (*Limiter, error) {
	if ratePerSec <= 0 {
		return nil, fmt.Errorf("ratePerSec must be positive, got %v", ratePerSec)
	}
	if burst <= 0 {
		return nil, fmt.Errorf("burst must be positive, got %d", burst)
	}
	if clk == nil {
		clk = realClock{}
	}
	return &Limiter{
		rate:    ratePerSec,
		burst:   float64(burst),
		clk:     clk,
		buckets: make(map[string]*bucket),
	}, nil
}

func (l *Limiter) Allow(key string) bool {
	return l.AllowN(key, 1)
}

func (l *Limiter) AllowN(key string, n int) bool {
	if n <= 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	} else {
		if elapsed := now.Sub(b.last); elapsed > 0 {
			b.tokens += elapsed.Seconds() * l.rate
			if b.tokens > l.burst {
				b.tokens = l.burst
			}
			b.last = now
		}
	}
	need := float64(n)
	if b.tokens < need {
		return false
	}
	b.tokens -= need
	return true
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}
