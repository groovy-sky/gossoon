package ratelimiter_test

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"eval/ratelimiter"
)

func TestRateLimiterHidden(t *testing.T) {
	t.Run("invalid_args", func(t *testing.T) {
		clk := ratelimiter.NewFakeClock(time.Unix(0, 0))
		if _, err := ratelimiter.New(0, 1, clk); err == nil {
			t.Fatal("rate=0 succeeded")
		}
		if _, err := ratelimiter.New(-1, 1, clk); err == nil {
			t.Fatal("rate=-1 succeeded")
		}
		if _, err := ratelimiter.New(1, 0, clk); err == nil {
			t.Fatal("burst=0 succeeded")
		}
	})

	t.Run("per_key_isolation", func(t *testing.T) {
		clk := ratelimiter.NewFakeClock(time.Unix(100, 0))
		lim, _ := ratelimiter.New(1, 1, clk)
		if !lim.Allow("a") {
			t.Fatal("a first should pass")
		}
		if lim.Allow("a") {
			t.Fatal("a second should fail")
		}
		if !lim.Allow("b") {
			t.Fatal("b should be independent of a")
		}
	})

	t.Run("allowN_and_cap_at_burst", func(t *testing.T) {
		clk := ratelimiter.NewFakeClock(time.Unix(100, 0))
		lim, _ := ratelimiter.New(2, 5, clk)
		if lim.AllowN("k", 0) || lim.AllowN("k", -2) {
			t.Fatal("non-positive AllowN must return false")
		}
		if lim.AllowN("k", 6) {
			t.Fatal("AllowN > burst should fail")
		}
		// Failed AllowN must not consume tokens
		if !lim.AllowN("k", 5) {
			t.Fatal("AllowN(5) should succeed after failed AllowN(6)")
		}
		clk.Advance(10 * time.Second) // would be +20, capped at 5
		if !lim.AllowN("k", 5) {
			t.Fatal("AllowN(5) after long advance should succeed")
		}
		if lim.Allow("k") {
			t.Fatal("tokens exceeded burst cap")
		}
	})

	t.Run("reset_restores_full_burst", func(t *testing.T) {
		clk := ratelimiter.NewFakeClock(time.Unix(100, 0))
		lim, _ := ratelimiter.New(1, 2, clk)
		lim.AllowN("k", 2)
		if lim.Allow("k") {
			t.Fatal("expected empty bucket")
		}
		lim.Reset("k")
		if !lim.AllowN("k", 2) {
			t.Fatal("expected full burst after Reset")
		}
	})

	t.Run("concurrent_access", func(t *testing.T) {
		clk := ratelimiter.NewFakeClock(time.Unix(100, 0))
		lim, _ := ratelimiter.New(10, 20, clk)
		var allowed atomic.Int32
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if lim.Allow("shared") {
					allowed.Add(1)
				}
			}()
		}
		wg.Wait()
		if got := allowed.Load(); got != 20 {
			t.Fatalf("allowed = %d, want exactly 20", got)
		}
	})
}
