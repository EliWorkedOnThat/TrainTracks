package traintracks

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrInvalidTimeframe is returned by NewFixedWindow for a timeframe <= 0.
// ErrInvalidCapacity is shared with the token bucket (tokenbucket.go).
var ErrInvalidTimeframe = errors.New("traintracks: timeframe must be greater than 0")

// FixedWindow is a fixed window rate limiter. Safe for concurrent use.
type FixedWindow struct {
	mu           sync.Mutex
	timeframe    time.Duration
	lastframe    time.Time
	requestcount int
	capacity     int
}

// FixedWindowConfig configures a FixedWindow.
type FixedWindowConfig struct {
	Timeframe time.Duration // length of each window
	Capacity  int           // max requests per window
}

// Validate returns all problems with c joined into one error, or nil.
func (c FixedWindowConfig) Validate() error {
	var errs []error

	if c.Timeframe <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidTimeframe, c.Timeframe))
	}
	if c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidCapacity, c.Capacity))
	}

	return errors.Join(errs...)
}

// NewFixedWindow returns a FixedWindow, or an error if config is invalid.
func NewFixedWindow(config FixedWindowConfig) (*FixedWindow, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	return &FixedWindow{
		timeframe: config.Timeframe,
		capacity:  config.Capacity,
		lastframe: time.Now(),
	}, nil
}

// Allow reports whether a request may proceed in the current window.
func (fw *FixedWindow) Allow() bool {
	fw.mu.Lock()
	defer fw.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(fw.lastframe)

	// Window over: jump ahead by every whole window that passed.
	if elapsed >= fw.timeframe {
		fw.lastframe = fw.lastframe.Add(elapsed.Truncate(fw.timeframe))
		fw.requestcount = 0
	}

	if fw.requestcount >= fw.capacity {
		return false
	}

	fw.requestcount++
	return true
}

// RetryAfter returns how long until a request would be allowed, or 0 if now.
func (fw *FixedWindow) RetryAfter() time.Duration {
	fw.mu.Lock()
	defer fw.mu.Unlock()

	elapsed := time.Since(fw.lastframe)
	if elapsed >= fw.timeframe || fw.requestcount < fw.capacity {
		return 0 // new window, or room left
	}
	return fw.timeframe - elapsed // until this window ends
}
