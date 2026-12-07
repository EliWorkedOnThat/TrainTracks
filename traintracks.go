package traintracks

//Imports
import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Errors returned by New when the Config is invalid.
// Callers can check for them with errors.Is.
var (
	ErrInvalidCapacity          = errors.New("traintracks: capacity must be a finite number greater than 0")
	ErrInvalidRefillRate        = errors.New("traintracks: refill rate must be a finite number greater than 0")
	ErrInvalidCooldown          = errors.New("traintracks: cooldown duration must not be negative")
	ErrInvalidInitialTokenCount = errors.New("traintracks: initial token count must be between 0 and capacity")
)

// Rate Limiter Structure
type RateLimiter struct {
	mu            sync.Mutex
	capacity      float64
	tokens        float64
	refillRate    float64
	cooldown      time.Duration
	cooldownUntil time.Time
	lastRefill    time.Time
}

type Config struct {
	Capacity          float64
	RefillRate        float64
	CooldownDuration  time.Duration
	InitialTokenCount float64
}

// Functions / Constructor Functions

// validate checks every field of the Config and returns all problems found,
// joined into a single error, or nil if the Config is valid.
func (c Config) validate() error {
	var errs []error

	if !isFinite(c.Capacity) || c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %g)", ErrInvalidCapacity, c.Capacity))
	}
	if !isFinite(c.RefillRate) || c.RefillRate <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %g)", ErrInvalidRefillRate, c.RefillRate))
	}
	if c.CooldownDuration < 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidCooldown, c.CooldownDuration))
	}
	if !isFinite(c.InitialTokenCount) || c.InitialTokenCount < 0 || c.InitialTokenCount > c.Capacity {
		errs = append(errs, fmt.Errorf("%w (got %g, capacity %g)", ErrInvalidInitialTokenCount, c.InitialTokenCount, c.Capacity))
	}

	return errors.Join(errs...) // nil when errs is empty
}

// isFinite reports whether f is a real number (not NaN or +/-Inf).
// NaN fails every comparison, so without this check NaN would pass "<= 0".
func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// New creates a RateLimiter from config. It returns an error if any
// field of config is invalid.
func New(config Config) (*RateLimiter, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return &RateLimiter{
		capacity:   config.Capacity,
		tokens:     config.InitialTokenCount,
		refillRate: config.RefillRate,
		cooldown:   config.CooldownDuration,
		lastRefill: time.Now(),
	}, nil
}

// Refill Tokens
func (rl *RateLimiter) refill(now time.Time) {
	elapsed := now.Sub(rl.lastRefill)
	if elapsed <= 0 {
		return // clock went backwards (or no time passed): nothing to add
	}

	earned := elapsed.Seconds() * rl.refillRate
	rl.tokens = min(rl.tokens+earned, rl.capacity)
	rl.lastRefill = now
}

// Allow reports whether a request may go ahead right now. Locking System.
func (rl *RateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.refill(time.Now()) //Continuously refill tokens and subtract them per usage

	if rl.tokens >= 1 {
		rl.tokens--
		return true
	}
	return false
}
