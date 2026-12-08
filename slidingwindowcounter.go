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

// validate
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
