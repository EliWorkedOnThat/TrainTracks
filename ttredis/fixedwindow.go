package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed fixedwindow.lua
var fixedWindowLua string

var fixedWindowScript = redis.NewScript(fixedWindowLua)

// FixedWindow is a fixed window rate limiter that keeps its state in Redis.
// Unlike traintracks.FixedWindow, each client's window starts at that
// client's first request, not when the limiter was made.
// Safe for concurrent use, also from many servers at once.
type FixedWindow struct {
	limiter
}

// NewFixedWindow returns a FixedWindow that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewFixedWindow(client redis.Scripter, name string, config traintracks.FixedWindowConfig) (*FixedWindow, error) {
	l, err := newLimiter(client, name, fixedWindowScript, config.Capacity, micros(config.Timeframe))
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &FixedWindow{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (fw *FixedWindow) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return fw.decide(ctx, key)
}
