package traintracks

// Limiter is implemented by every rate limiting algorithm in this package.
type Limiter interface {
	// Allow reports whether a request may proceed now.
	Allow() bool
}

// Compile-time checks that each algorithm satisfies Limiter.
var (
	_ Limiter = (*TokenBucket)(nil)
	_ Limiter = (*FixedWindow)(nil)
	_ Limiter = (*SlidingWindow)(nil)
	_ Limiter = (*SlidingWindowCounter)(nil)
	_ Limiter = (*LeakyBucket)(nil)
	_ Limiter = (*TrafficLight)(nil)
)
