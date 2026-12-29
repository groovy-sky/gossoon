package ratelimiter_test

import (
	"testing"
	"time"

	"eval/ratelimiter"
)

func TestExampleRateLimiter(t *testing.T) {
	clk := ratelimiter.NewFakeClock(time.Unix(1000, 0))
	lim, err := ratelimiter.New(2, 2, clk)
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	if !lim.Allow("u1") || !lim.Allow("u1") {
		t.Fatal("expected initial burst of 2 to be allowed")
	}
	if lim.Allow("u1") {
		t.Fatal("expected 3rd request to be denied")
	}
	clk.Advance(500 * time.Millisecond)
	if !lim.Allow("u1") {
		t.Fatal("expected refill of 1 token after 500ms")
	}
}
