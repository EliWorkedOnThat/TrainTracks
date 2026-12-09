package traintracks

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// SlidingWindow is a sliding log rate limiter. Safe for concurrent use.
type SlidingWindow struct {
	mu       sync.Mutex
	capacity int
	window   time.Duration
	requests []time.Time // allowed request times, oldest first
}

// SlidingWindowConfig configures a SlidingWindow.
type SlidingWindowConfig struct {
	Capacity int           // max requests in any window
	Window   time.Duration // length of the window, measured back from now
}

// validate returns all problems with c joined into one error, or nil.
func (c SlidingWindowConfig) validate() error {
	var errs []error

	if c.Window <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidTimeframe, c.Window))
	}
	if c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidCapacity, c.Capacity))
	}

	return errors.Join(errs...)
}

// NewSlidingWindow returns a SlidingWindow, or an error if config is invalid.
func NewSlidingWindow(config SlidingWindowConfig) (*SlidingWindow, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return &SlidingWindow{
		capacity: config.Capacity,
		window:   config.Window,
	}, nil
}

// Allow reports whether a request may proceed now.
func (sw *SlidingWindow) Allow() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-sw.window) // times at or before cutoff no longer count

	// Skip expired times; they're oldest first, so stop at the first live one.
	validIdx := 0
	for validIdx < len(sw.requests) && !sw.requests[validIdx].After(cutoff) {
		validIdx++
	}
	sw.requests = sw.requests[validIdx:]

	// Full: don't record this request.
	if len(sw.requests) >= sw.capacity {
		return false
	}

	sw.requests = append(sw.requests, now)
	return true
}

// RetryAfter returns how long until a request would be allowed, or 0 if now.
func (sw *SlidingWindow) RetryAfter() time.Duration {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-sw.window)

	// Same skip as Allow, on a local copy so the log isn't changed.
	live := sw.requests
	for len(live) > 0 && !live[0].After(cutoff) {
		live = live[1:]
	}

	if len(live) < sw.capacity {
		return 0
	}
	return live[0].Add(sw.window).Sub(now) // until the oldest expires
}
