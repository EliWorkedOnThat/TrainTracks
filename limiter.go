package traintracks

import (
	"context"
	"math"
	"time"
)

// Limiter is implemented by every rate limiting algorithm in this package.
type Limiter interface {
	// Allow reports whether a request may proceed now.
	Allow() bool
}

// RetryAfterer is optionally implemented by a Limiter to tell the user when they can retry again.
type RetryAfterer interface {
	RetryAfter() time.Duration
}

// Decision is the result of asking a KeyedLimiter about one request.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration // how long until allowed; 0 if allowed or unknown
}

// KeyedLimiter limits many clients at once, each identified by a key.
// PerClient and the limiters in ttredis implement it.
type KeyedLimiter interface {
	Decide(ctx context.Context, key string) (Decision, error)
}

// Compile-time checks that each type satisfies the interfaces it should.
var (
	_ Limiter = (*TokenBucket)(nil)
	_ Limiter = (*FixedWindow)(nil)
	_ Limiter = (*SlidingWindow)(nil)
	_ Limiter = (*SlidingWindowCounter)(nil)
	_ Limiter = (*LeakyBucket)(nil)
	_ Limiter = (*TrafficLight)(nil)

	_ RetryAfterer = (*TokenBucket)(nil)
	_ RetryAfterer = (*FixedWindow)(nil)
	_ RetryAfterer = (*SlidingWindow)(nil)
	_ RetryAfterer = (*SlidingWindowCounter)(nil)
	_ RetryAfterer = (*LeakyBucket)(nil)
	_ RetryAfterer = (*TrafficLight)(nil)

	_ KeyedLimiter = (*PerClient)(nil)
)

// secondsToWait converts a wait in seconds to a Duration, rounded up
// plus 1ns so float rounding can't leave it just short of enough.
// Waits too long for a Duration become the longest Duration.
func secondsToWait(s float64) time.Duration {
	ns := math.Ceil(s * float64(time.Second))
	if ns >= math.MaxInt64 { // converting would overflow
		return math.MaxInt64
	}
	return time.Duration(ns) + 1
}
