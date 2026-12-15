package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed slidingwindow.lua
var slidingWindowLua string

var slidingWindowScript = redis.NewScript(slidingWindowLua)

// SlidingWindow is a sliding log rate limiter that keeps its state in Redis.
// It stores one entry per allowed request, so large capacities use more
// Redis memory than the other limiters.
// Safe for concurrent use, also from many servers at once.
type SlidingWindow struct {
	limiter
}

// NewSlidingWindow returns a SlidingWindow that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewSlidingWindow(client redis.Scripter, name string, config traintracks.SlidingWindowConfig) (*SlidingWindow, error) {
	l, err := newLimiter(client, name, slidingWindowScript, config.Capacity, micros(config.Window))
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &SlidingWindow{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (sw *SlidingWindow) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return sw.decide(ctx, key)
}
