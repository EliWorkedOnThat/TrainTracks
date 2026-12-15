package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed slidingwindowcounter.lua
var slidingWindowCounterLua string

var slidingWindowCounterScript = redis.NewScript(slidingWindowCounterLua)

// SlidingWindowCounter is a sliding window counter rate limiter that keeps
// its state in Redis. Each client's first window starts at its first request.
// Safe for concurrent use, also from many servers at once.
type SlidingWindowCounter struct {
	limiter
}

// NewSlidingWindowCounter returns a SlidingWindowCounter that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewSlidingWindowCounter(client redis.Scripter, name string, config traintracks.SlidingWindowCounterConfig) (*SlidingWindowCounter, error) {
	l, err := newLimiter(client, name, slidingWindowCounterScript, config.Capacity, micros(config.Window))
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &SlidingWindowCounter{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (swc *SlidingWindowCounter) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return swc.decide(ctx, key)
}
