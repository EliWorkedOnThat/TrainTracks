package traintracks

import (
	"errors"
	"sync"
)

// ErrNilNewLimiter is returned by NewPerClient when NewLimiter is nil.
var ErrNilNewLimiter = errors.New("traintracks: NewLimiter must not be nil")

// PerClient gives each client (IP, client ID, ...) its own Limiter.
// Safe for concurrent use.
type PerClient struct {
	mu         sync.Mutex
	clients    map[string]Limiter
	newLimiter func() Limiter
}

// PerClientConfig configures a PerClient.
type PerClientConfig struct {
	NewLimiter func() Limiter // builds a fresh limiter for each new client
}

// validate returns all problems with c joined into one error, or nil.
func (c PerClientConfig) validate() error {
	var errs []error

	if c.NewLimiter == nil {
		errs = append(errs, ErrNilNewLimiter)
	}

	return errors.Join(errs...)
}

// NewPerClient returns a PerClient, or an error if config is invalid.
func NewPerClient(config PerClientConfig) (*PerClient, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	return &PerClient{
		clients:    make(map[string]Limiter),
		newLimiter: config.NewLimiter,
	}, nil
}

// Allow reports whether the client identified by key may proceed.
// A client seen for the first time gets a new Limiter.
func (pc *PerClient) Allow(key string) bool {
	pc.mu.Lock()
	defer pc.mu.Unlock()

	l, ok := pc.clients[key]
	if !ok {
		l = pc.newLimiter()
		pc.clients[key] = l
	}

	return l.Allow()
}
