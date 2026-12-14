package traintracks

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Errors returned by NewTrafficLight for an invalid TrafficLightConfig. Check with errors.Is.
// ErrInvalidCapacity is shared.
var (
	ErrInvalidGreenTime = errors.New("traintracks: green time must be greater than 0")
	ErrInvalidRedTime   = errors.New("traintracks: red time must be greater than 0")
	ErrInvalidCycle     = errors.New("traintracks: green time + red time is too long")
)

// TrafficLight is a traffic light rate limiter: it allows up to capacity
// requests while green, rejects all while red, then repeats.
// Safe for concurrent use.
type TrafficLight struct {
	mu         sync.Mutex
	capacity   int
	greenTime  time.Duration
	redTime    time.Duration
	cycleStart time.Time // start of the current green phase
	count      int       // requests allowed this green phase
}

// TrafficLightConfig configures a TrafficLight.
type TrafficLightConfig struct {
	Capacity  int           // max requests per green phase
	GreenTime time.Duration // how long requests are allowed
	RedTime   time.Duration // how long all requests are rejected
}

// Validate returns all problems with c joined into one error, or nil.
func (c TrafficLightConfig) Validate() error {
	var errs []error

	if c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidCapacity, c.Capacity))
	}
	if c.GreenTime <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidGreenTime, c.GreenTime))
	}
	if c.RedTime <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidRedTime, c.RedTime))
	}
	// Rearranged from GreenTime+RedTime > MaxInt64, which would overflow itself.
	if c.GreenTime > 0 && c.RedTime > 0 && c.GreenTime > math.MaxInt64-c.RedTime {
		errs = append(errs, fmt.Errorf("%w (got green %s, red %s)", ErrInvalidCycle, c.GreenTime, c.RedTime))
	}

	return errors.Join(errs...)
}

// NewTrafficLight returns a TrafficLight starting at green, or an error if config is invalid.
func NewTrafficLight(config TrafficLightConfig) (*TrafficLight, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	return &TrafficLight{
		capacity:   config.Capacity,
		greenTime:  config.GreenTime,
		redTime:    config.RedTime,
		cycleStart: time.Now(),
	}, nil
}

// Allow reports whether a request may proceed: only while green,
// and at most capacity times per green phase.
func (tl *TrafficLight) Allow() bool {
	tl.mu.Lock()
	defer tl.mu.Unlock()

	now := time.Now()
	cycle := tl.greenTime + tl.redTime
	elapsed := now.Sub(tl.cycleStart)

	if elapsed >= cycle {
		tl.cycleStart = tl.cycleStart.Add(elapsed.Truncate(cycle))
		tl.count = 0
		elapsed = now.Sub(tl.cycleStart)
	}

	if elapsed >= tl.greenTime {
		return false
	}

	if tl.count >= tl.capacity {
		return false
	}

	tl.count++
	return true
}

// RetryAfter returns how long until a request would be allowed, or 0 if now.
func (tl *TrafficLight) RetryAfter() time.Duration {
	tl.mu.Lock()
	defer tl.mu.Unlock()

	cycle := tl.greenTime + tl.redTime
	elapsed := time.Since(tl.cycleStart)
	count := tl.count

	if elapsed >= cycle {
		elapsed %= cycle // a later cycle, which starts fresh
		count = 0
	}

	if elapsed < tl.greenTime && count < tl.capacity {
		return 0
	}
	return cycle - elapsed // until the next green
}
