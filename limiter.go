package traintracks

import (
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

// Compile-time checks that each algorithm satisfies Limiter and RetryAfterer.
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
)

// secondsToWait converts a wait in seconds to a Duration, rounded up
// plus 1ns so float rounding can't leave it just short of enough.
func secondsToWait(s float64) time.Duration {
	return time.Duration(math.Ceil(s*float64(time.Second))) + 1
}
