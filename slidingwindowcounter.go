package traintracks

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// SlidingWindowCounter is a sliding window counter rate limiter.
// Safe for concurrent use.
type SlidingWindowCounter struct {
	mu                    sync.Mutex
	capacity              int
	window                time.Duration
	windowStart           time.Time
	currentWindowRequests int
	lastWindowRequests    int
}

// SlidingWindowCounterConfig configures a SlidingWindowCounter.
type SlidingWindowCounterConfig struct {
	Window   time.Duration // length of each window
	Capacity int           // max requests in any window
}

// validate returns all problems with c joined into one error, or nil.
func (c SlidingWindowCounterConfig) validate() error {
	var errs []error

	if c.Window <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidTimeframe, c.Window))
	}
	if c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidCapacity, c.Capacity))
	}

	return errors.Join(errs...)
}

// NewSlidingWindowCounter returns a SlidingWindowCounter, or an error if config is invalid.
func NewSlidingWindowCounter(config SlidingWindowCounterConfig) (*SlidingWindowCounter, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return &SlidingWindowCounter{
		window:      config.Window,
		capacity:    config.Capacity,
		windowStart: time.Now(),
	}, nil
}

// Allow reports whether a request may proceed, estimating the count over
// the last full window from the current and previous window counts.
func (swc *SlidingWindowCounter) Allow() bool {
	swc.mu.Lock()
	defer swc.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(swc.windowStart)

	// Window over: roll the counts forward.
	if elapsed >= swc.window {
		if elapsed >= 2*swc.window {
			swc.lastWindowRequests = 0 // 2+ windows passed: previous window was empty
		} else {
			swc.lastWindowRequests = swc.currentWindowRequests // current becomes previous
		}
		swc.currentWindowRequests = 0
		swc.windowStart = swc.windowStart.Add(elapsed.Truncate(swc.window))
		elapsed = now.Sub(swc.windowStart)
	}

	// Share of the previous window still inside the sliding window.
	fraction := float64(elapsed) / float64(swc.window)
	estimate := float64(swc.lastWindowRequests)*(1-fraction) + float64(swc.currentWindowRequests)

	if estimate >= float64(swc.capacity) {
		return false
	}

	swc.currentWindowRequests++
	return true
}

// RetryAfter returns how long until a request would be allowed, or 0 if now.
func (swc *SlidingWindowCounter) RetryAfter() time.Duration {
	swc.mu.Lock()
	defer swc.mu.Unlock()

	// Same roll as Allow, into locals so the counts aren't changed.
	elapsed := time.Since(swc.windowStart)
	last, cur := swc.lastWindowRequests, swc.currentWindowRequests
	if elapsed >= 2*swc.window {
		return 0 // both windows empty
	}
	if elapsed >= swc.window {
		last, cur = cur, 0
		elapsed -= swc.window
	}

	w := swc.window.Seconds()
	at := elapsed.Seconds()
	capacity := float64(swc.capacity)

	if float64(last)*(1-at/w)+float64(cur) < capacity {
		return 0
	}

	// Current window full (Allow never lets cur pass capacity): the next
	// window starts with cur as its fading previous count, so 1ns in is enough.
	if cur >= swc.capacity {
		return secondsToWait(w - at)
	}

	// The previous window's share fades over time. Solve for the moment t
	// it fits in the room left: last*(1 - t/w) < capacity - cur.
	t := w * (1 - (capacity-float64(cur))/float64(last))
	return secondsToWait(t - at)
}
