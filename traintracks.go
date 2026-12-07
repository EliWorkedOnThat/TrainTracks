package traintracks

//Imports
import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Errors returned by New when the Config is invalid.
// Callers can check for them with errors.Is.
var (
	ErrInvalidCapacity          = errors.New("traintracks: capacity must be greater than 0")
	ErrInvalidRefillRate        = errors.New("traintracks: refill rate must be greater than 0")
	ErrInvalidCooldown          = errors.New("traintracks: cooldown duration must not be negative")
	ErrInvalidInitialTokenCount = errors.New("traintracks: initial token count must be between 0 and capacity")
)

// Rate Limiter Structure
type RateLimiter struct {
	mu            sync.Mutex
	capacity      int
	tokens        int
	refillRate    int
	cooldown      time.Duration
	cooldownUntil time.Time
	lastRefill    time.Time
}

type Config struct {
	Capacity          int
	RefillRate        int
	CooldownDuration  time.Duration
	InitialTokenCount int
}

// Functions / Constructor Functions

// validate checks every field of the Config and returns all problems found,
// joined into a single error, or nil if the Config is valid.
func (c Config) validate() error {
	var errs []error

	if c.Capacity <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidCapacity, c.Capacity))
	}
	if c.RefillRate <= 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidRefillRate, c.RefillRate))
	}
	if c.CooldownDuration < 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidCooldown, c.CooldownDuration))
	}
	if c.InitialTokenCount < 0 || c.InitialTokenCount > c.Capacity {
		errs = append(errs, fmt.Errorf("%w (got %d, capacity %d)", ErrInvalidInitialTokenCount, c.InitialTokenCount, c.Capacity))
	}

	return errors.Join(errs...) // nil when errs is empty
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
