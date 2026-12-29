# Task: Multi-File Rate Limiter with Injected Clock

Implement a concurrency-safe per-key token-bucket rate limiter with an injected clock across `clock.go` and `limiter.go` (`package ratelimiter`) using only the Go standard library.

## Required API

```go
package ratelimiter

type Clock interface {
	Now() time.Time
}

type FakeClock struct { ... }

func NewFakeClock(start time.Time) *FakeClock
func (c *FakeClock) Now() time.Time
func (c *FakeClock) Advance(d time.Duration)

type Limiter struct { ... }

func New(ratePerSec float64, burst int, clk Clock) (*Limiter, error)
func (l *Limiter) Allow(key string) bool
func (l *Limiter) AllowN(key string, n int) bool
func (l *Limiter) Reset(key string)
```

## Behavior

- `FakeClock` is concurrency-safe: `Now()` returns the current fake time, and `Advance(d)` adds `d` (ignoring `d < 0` or advancing by `d` when `d >= 0`).
- `New(ratePerSec, burst, clk)` returns an error if `ratePerSec <= 0` or `burst <= 0`. If `clk == nil`, default to the system clock (`time.Now`).
- Each distinct `key` gets its own independent token bucket starting full with `float64(burst)` tokens at first use.
- On each `AllowN(key, n)`:
  - If `n <= 0`, return `false`.
  - Refill tokens by `elapsed.Seconds() * ratePerSec` (if `elapsed > 0`), capped at `float64(burst)`.
  - If available tokens `>= float64(n)`, subtract `float64(n)` and return `true`; otherwise leave tokens unchanged and return `false`.
- `Allow(key)` is equivalent to `AllowN(key, 1)`.
- `Reset(key)` removes the stored bucket for `key` so its next request starts fresh with full burst capacity.
- All `Limiter` and `FakeClock` methods must be safe for concurrent use (`go test -race`).
