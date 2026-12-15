package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed leakybucket.lua
var leakyBucketLua string

var leakyBucketScript = redis.NewScript(leakyBucketLua)

// LeakyBucket is a leaky bucket rate limiter that keeps its state in Redis.
// Safe for concurrent use, also from many servers at once.
type LeakyBucket struct {
	limiter
}

// NewLeakyBucket returns a LeakyBucket that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewLeakyBucket(client redis.Scripter, name string, config traintracks.LeakyBucketConfig) (*LeakyBucket, error) {
	l, err := newLimiter(client, name, leakyBucketScript, config.Capacity, config.LeakRate)
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &LeakyBucket{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (lb *LeakyBucket) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return lb.decide(ctx, key)
}
