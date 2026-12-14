package traintracks

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Errors returned by NewTokenBucket for an invalid TokenBucketConfig. Check with errors.Is.
var (
	ErrInvalidCapacity          = errors.New("traintracks: capacity must be a finite number not smaller than 1")
	ErrInvalidRefillRate        = errors.New("traintracks: refill rate must be a finite number greater than 0")
	ErrInvalidCooldown          = errors.New("traintracks: cooldown duration must not be negative")
	ErrInvalidInitialTokenCount = errors.New("traintracks: initial token count must be between 0 and capacity")
)

// TokenBucket is a token bucket rate limiter. Safe for concurrent use.
type TokenBucket struct {
	mu            sync.Mutex
	capacity      float64
	tokens        float64
	refillRate    float64
	cooldown      time.Duration
	cooldownUntil time.Time
	lastRefill    time.Time
}

// TokenBucketConfig configures a TokenBucket.
type TokenBucketConfig struct {
	Capacity          float64       // max tokens (largest burst)
	RefillRate        float64       // tokens added per second
	CooldownDuration  time.Duration // lockout after running out; 0 = none
	InitialTokenCount float64       // tokens at start, 0 to Capacity
}

// Validate returns all problems with c joined into one error, or nil.
func (c TokenBucketConfig) Validate() error {
	var errs []error

	if !isFinite(c.Capacity) || c.Capacity < 1 {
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

	return errors.Join(errs...) // nil if errs is empty
}

// isFinite rejects NaN and ±Inf. NaN would otherwise pass "<= 0" checks.
func isFinite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// NewTokenBucket returns a TokenBucket, or an error if config is invalid.
func NewTokenBucket(config TokenBucketConfig) (*TokenBucket, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	return &TokenBucket{
		capacity:   config.Capacity,
		tokens:     config.InitialTokenCount,
		refillRate: config.RefillRate,
		cooldown:   config.CooldownDuration,
		lastRefill: time.Now(),
	}, nil
}

// refill adds tokens earned since lastRefill, capped at capacity.
// Caller must hold rl.mu.
func (rl *TokenBucket) refill(now time.Time) {
	elapsed := now.Sub(rl.lastRefill)
	if elapsed <= 0 {
		return // clock went backwards
	}

	earned := elapsed.Seconds() * rl.refillRate
	rl.tokens = min(rl.tokens+earned, rl.capacity)
	rl.lastRefill = now
}

// Allow reports whether a request may proceed, using one token if so.
// Running out of tokens starts a cooldown that rejects all requests
// until it ends. Tokens keep refilling during the cooldown.
func (rl *TokenBucket) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	rl.refill(now)

	// Checked before the cooldown is set, so rejections don't extend it.
	if now.Before(rl.cooldownUntil) {
		return false
	}

	if rl.tokens >= 1 {
		rl.tokens--
		return true
	}

	rl.cooldownUntil = now.Add(rl.cooldown)
	return false
}

// RetryAfter returns how long until a request would be allowed, or 0 if now:
// the longer of the cooldown and the time to refill one token.
func (rl *TokenBucket) RetryAfter() time.Duration {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Same math as refill, into a local so the bucket isn't changed.
	tokens := rl.tokens
	if elapsed := now.Sub(rl.lastRefill); elapsed > 0 {
		tokens = min(tokens+elapsed.Seconds()*rl.refillRate, rl.capacity)
	}

	var refillWait time.Duration
	if tokens < 1 {
		refillWait = secondsToWait((1 - tokens) / rl.refillRate)
	}

	return max(rl.cooldownUntil.Sub(now), refillWait, 0)
}

// InCooldown reports whether the limiter is in a cooldown.
// For info only (logs, metrics): use Allow to decide whether to proceed.
func (rl *TokenBucket) InCooldown() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	return time.Now().Before(rl.cooldownUntil)
}

// CooldownRemaining returns the time left in the cooldown, or 0 if none.
// For the full wait (cooldown or refill), use RetryAfter.
func (rl *TokenBucket) CooldownRemaining() time.Duration {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	return max(time.Until(rl.cooldownUntil), 0)
}
