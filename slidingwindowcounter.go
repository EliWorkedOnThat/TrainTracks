package traintracks

import (
	"errors"
	"fmt"
	"math"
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

// Validate returns all problems with c joined into one error, or nil.
func (c SlidingWindowCounterConfig) Validate() error {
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
	if err := config.Validate(); err != nil {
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
		if elapsed-swc.window >= swc.window { // not 2*window: that can overflow
			swc.lastWindowRequests = 0 // 2+ windows passed: previous window was empty
		} else {
			swc.lastWindowRequests = swc.currentWindowRequests // current becomes previous
		}
		swc.currentWindowRequests = 0
		swc.windowStart = swc.windowStart.Add(elapsed.Truncate(swc.window))
		elapsed = now.Sub(swc.windowStart)
	}

	if swc.estimate(elapsed, swc.lastWindowRequests, swc.currentWindowRequests) >= float64(swc.capacity) {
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
	if elapsed >= swc.window {
		elapsed -= swc.window // safe: elapsed >= window
		if elapsed >= swc.window {
			return 0 // 2+ windows passed: both empty
		}
		last, cur = cur, 0
	}

	w := swc.window.Seconds()
	at := elapsed.Seconds()
	capacity := float64(swc.capacity)

	if swc.estimate(elapsed, last, cur) < capacity {
		return 0
	}

	var wait time.Duration
	if cur >= swc.capacity {
		// Current window full (Allow never lets cur pass capacity): the next
		// window starts with cur as its fading previous count, so 1ns in is enough.
		wait = secondsToWait(w - at)
	} else {
		// The previous window's share fades over time. Solve for the moment t
		// it fits in the room left: last*(1 - t/w) < capacity - cur.
		t := w * (1 - (capacity-float64(cur))/float64(last))
		wait = secondsToWait(t - at)
	}

	// Floats can miss a tiny fade in a huge window, so check the answer with
	// estimate itself and push it later until a request really fits.
	for step := time.Duration(1); !swc.fitsAfter(elapsed, wait, last, cur); step *= 2 {
		if wait > math.MaxInt64-step {
			return math.MaxInt64
		}
		wait += step
	}
	return wait
}

// fitsAfter reports whether Allow would let a request in wait from now,
// elapsed into the current window with counts last and cur.
func (swc *SlidingWindowCounter) fitsAfter(elapsed, wait time.Duration, last, cur int) bool {
	later := wait - (swc.window - elapsed) // time into the next window; can't overflow, unlike elapsed+wait
	if later < 0 {
		return swc.estimate(elapsed+wait, last, cur) < float64(swc.capacity) // still this window
	}
	if later >= swc.window {
		return true // 2+ windows on: both empty
	}
	return swc.estimate(later, cur, 0) < float64(swc.capacity) // cur becomes the fading previous count
}

// estimate guesses how many requests the sliding window holds, elapsed into
// the current fixed window. Allow and RetryAfter share it so they can't
// disagree through different float rounding.
func (swc *SlidingWindowCounter) estimate(elapsed time.Duration, last, cur int) float64 {
	fraction := float64(elapsed) / float64(swc.window) // share of the previous window that has slid out
	return float64(last)*(1-fraction) + float64(cur)
}
