package traintracks

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Errors returned by NewPerClient for an invalid PerClientConfig. Check with errors.Is.
var (
	ErrNilNewLimiter      = errors.New("traintracks: NewLimiter must not be nil")
	ErrInvalidIdleTimeout = errors.New("traintracks: idle timeout must not be negative")
)

// PerClient gives each client (IP, client ID, ...) its own Limiter.
// Safe for concurrent use.
type PerClient struct {
	mu          sync.Mutex
	clients     map[string]*clientEntry
	newLimiter  func() Limiter
	idleTimeout time.Duration
	lastSweep   time.Time // when idle clients were last removed
}

// clientEntry is one client's limiter and when it last made a request.
type clientEntry struct {
	limiter  Limiter
	lastSeen time.Time
}

// PerClientConfig configures a PerClient.
type PerClientConfig struct {
	NewLimiter  func() Limiter // builds a fresh limiter for each new client
	IdleTimeout time.Duration  // forget clients idle this long; 0 = never
}

// Validate returns all problems with c joined into one error, or nil.
func (c PerClientConfig) Validate() error {
	var errs []error

	if c.NewLimiter == nil {
		errs = append(errs, ErrNilNewLimiter)
	}

	if c.IdleTimeout < 0 {
		errs = append(errs, fmt.Errorf("%w (got %s)", ErrInvalidIdleTimeout, c.IdleTimeout))
	}

	return errors.Join(errs...)
}

// NewPerClient returns a PerClient, or an error if config is invalid.
func NewPerClient(config PerClientConfig) (*PerClient, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	return &PerClient{
		clients:     make(map[string]*clientEntry),
		newLimiter:  config.NewLimiter,
		idleTimeout: config.IdleTimeout,
		lastSweep:   time.Now(),
	}, nil
}

// Allow reports whether the client identified by key may proceed.
// A client seen for the first time gets a new Limiter.
func (pc *PerClient) Allow(key string) bool {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	now := time.Now()
	pc.sweep(now)

	e, ok := pc.clients[key]
	if !ok {
		e = &clientEntry{limiter: pc.newLimiter()}
		pc.clients[key] = e
	}
	e.lastSeen = now

	return e.limiter.Allow()
}

// RetryAfter returns how long until the client identified by key may
// proceed, or 0 if now, if the client is unknown, or if its Limiter
// doesn't implement RetryAfterer. Unlike Allow, it doesn't count as activity.
func (pc *PerClient) RetryAfter(key string) time.Duration {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	e, ok := pc.clients[key]
	if !ok {
		return 0
	}

	ra, ok := e.limiter.(RetryAfterer) // does this limiter have the method?
	if !ok {
		return 0
	}
	return ra.RetryAfter()
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It implements KeyedLimiter; ctx is unused
// and the error is always nil.
func (pc *PerClient) Decide(ctx context.Context, key string) (Decision, error) {
	if pc.Allow(key) {
		return Decision{Allowed: true}, nil
	}
	return Decision{RetryAfter: pc.RetryAfter(key)}, nil
}

// sweep removes clients idle for at least idleTimeout. It runs at most
// once per idleTimeout, so a client may linger up to twice that long.
// Caller must hold pc.mu.
func (pc *PerClient) sweep(now time.Time) {
	if pc.idleTimeout == 0 || now.Sub(pc.lastSweep) < pc.idleTimeout {
		return
	}

	for key, e := range pc.clients {
		if now.Sub(e.lastSeen) >= pc.idleTimeout {
			delete(pc.clients, key) // safe while ranging
		}
	}
	pc.lastSweep = now
}
