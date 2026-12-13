package traintracks

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"sync"
	"time"
)

// Errors returned by NewPerClient for an invalid PerClientConfig. Check with errors.Is.
var (
	ErrNilNewLimiter      = errors.New("traintracks: NewLimiter must not be nil")
	ErrInvalidIdleTimeout = errors.New("traintracks: idle timeout must not be negative")
	ErrInvalidMaxClients  = errors.New("traintracks: max clients must not be negative")
)

// numShards is how many shards a PerClient splits its clients into.
const (
	numShards = 64
)

// PerClient gives each client (IP, client ID, ...) its own Limiter.
// Safe for concurrent use.
type PerClient struct {
	shards      [numShards]shard
	seed        maphash.Seed
	newLimiter  func() Limiter
	idleTimeout time.Duration
	maxPerShard int // 0 = no limit
}

// shard is one part of a PerClient's clients, with its own lock.
type shard struct {
	mu        sync.Mutex
	clients   map[string]*clientEntry
	lastSweep time.Time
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
	MaxClients  int            // about the most clients kept at once; 0 = no limit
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

	if c.MaxClients < 0 {
		errs = append(errs, fmt.Errorf("%w (got %d)", ErrInvalidMaxClients, c.MaxClients))
	}

	return errors.Join(errs...)
}

// NewPerClient returns a PerClient, or an error if config is invalid.
func NewPerClient(config PerClientConfig) (*PerClient, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}

	pc := &PerClient{
		seed:        maphash.MakeSeed(), // random per PerClient
		newLimiter:  config.NewLimiter,
		idleTimeout: config.IdleTimeout,
		maxPerShard: (config.MaxClients + numShards - 1) / numShards, // divide, rounding up
	}

	now := time.Now()
	for i := range pc.shards {
		pc.shards[i].clients = make(map[string]*clientEntry)
		pc.shards[i].lastSweep = now
	}

	return pc, nil
}

// shardFor returns the shard that holds key. A key always maps to the same shard.
func (pc *PerClient) shardFor(key string) *shard {
	h := maphash.String(pc.seed, key)
	return &pc.shards[h%numShards]
}

// Allow reports whether the client identified by key may proceed.
// A client seen for the first time gets a new Limiter, or is rejected
// if its shard already holds its share of MaxClients.
func (pc *PerClient) Allow(key string) bool {
	s := pc.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	s.sweep(now, pc.idleTimeout)

	e, ok := s.clients[key]
	if !ok {
		if pc.maxPerShard > 0 && len(s.clients) >= pc.maxPerShard {
			return false // full: never evict, that would reset someone's limit
		}
		e = &clientEntry{limiter: pc.newLimiter()}
		s.clients[key] = e
	}
	e.lastSeen = now

	return e.limiter.Allow()
}

// RetryAfter returns how long until the client identified by key may
// proceed, or 0 if now, if the client is unknown, or if its Limiter
// doesn't implement RetryAfterer. Unlike Allow, it doesn't count as activity.
func (pc *PerClient) RetryAfter(key string) time.Duration {
	s := pc.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()

	e, ok := s.clients[key]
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

// sweep removes this shard's clients idle for at least idleTimeout. It runs
// at most once per idleTimeout, and only when a request reaches this shard,
// so an idle client lingers until its shard sees traffic again.
// Caller must hold s.mu.
func (s *shard) sweep(now time.Time, idleTimeout time.Duration) {
	if idleTimeout == 0 || now.Sub(s.lastSweep) < idleTimeout {
		return
	}

	for key, e := range s.clients {
		if now.Sub(e.lastSeen) >= idleTimeout {
			delete(s.clients, key) // safe while ranging
		}
	}
	s.lastSweep = now
}
