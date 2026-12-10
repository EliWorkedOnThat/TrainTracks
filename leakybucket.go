package traintracks

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrInvalidLeakRate is returned by NewLeakyBucket for a leak rate that is
// not a finite number greater than 0. ErrInvalidCapacity is shared.
var ErrInvalidLeakRate = errors.New("traintracks: leak rate must be a finite number greater than 0")

// LeakyBucket is a leaky bucket rate limiter. Safe for concurrent use.
type LeakyBucket struct {
	mu       sync.Mutex
	leakRate float64   // water drained per second
	capacity float64   // bucket size
	level    float64   // water in the bucket now
	lastLeak time.Time // when we last drained
}

// LeakyBucketConfig configures a LeakyBucket.
type LeakyBucketConfig struct {
	LeakRate float64 // requests drained per second (long-run rate)
	Capacity float64 // bucket size (largest burst)
}

// Validate returns all problems with c joined into one error, or nil.
func (c LeakyBucketConfig) Validate() error {
	var errs []error

	if !isFinite(c.Capacity) || c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %g)", ErrInvalidCapacity, c.Capacity))
	}
	if !isFinite(c.LeakRate) || c.LeakRate <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %g)", ErrInvalidLeakRate, c.LeakRate))
	}

	return errors.Join(errs...)
}

// NewLeakyBucket returns an empty LeakyBucket, or an error if config is invalid.
func NewLeakyBucket(config LeakyBucketConfig) (*LeakyBucket, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	return &LeakyBucket{
		leakRate: config.LeakRate,
		capacity: config.Capacity,
		lastLeak: time.Now(),
	}, nil
}

// leak drains water lost since lastLeak, never below 0.
// Caller must hold lb.mu.
func (lb *LeakyBucket) leak(now time.Time) {
	elapsed := now.Sub(lb.lastLeak)
	if elapsed <= 0 {
		return // clock went backwards
	}

	leaked := elapsed.Seconds() * lb.leakRate
	lb.level = max(lb.level-leaked, 0)
	lb.lastLeak = now
}

// Allow reports whether a request may proceed, adding one unit of water
// if so. Rejects when one more unit would overflow the bucket.
func (lb *LeakyBucket) Allow() bool {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	lb.leak(time.Now())

	if lb.level+1 > lb.capacity {
		return false
	}

	lb.level++
	return true
}

// RetryAfter returns how long until a request would be allowed, or 0 if now.
func (lb *LeakyBucket) RetryAfter() time.Duration {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	// Same math as leak, into a local so the bucket isn't changed.
	level := lb.level
	if elapsed := time.Since(lb.lastLeak); elapsed > 0 {
		level = max(level-elapsed.Seconds()*lb.leakRate, 0)
	}

	overflow := level + 1 - lb.capacity // water that must drain first
	if overflow <= 0 {
		return 0
	}
	return secondsToWait(overflow / lb.leakRate)
}
