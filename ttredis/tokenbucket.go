package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed tokenbucket.lua
var tokenBucketLua string

var tokenBucketScript = redis.NewScript(tokenBucketLua)

// TokenBucket is a token bucket rate limiter that keeps its state in Redis.
// A client idle long enough to refill completely is forgotten, and starts
// again with InitialTokenCount tokens.
// Safe for concurrent use, also from many servers at once.
type TokenBucket struct {
	limiter
}

// NewTokenBucket returns a TokenBucket that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewTokenBucket(client redis.Scripter, name string, config traintracks.TokenBucketConfig) (*TokenBucket, error) {
	l, err := newLimiter(client, name, tokenBucketScript, config.Capacity, config.RefillRate, config.CooldownDuration.Microseconds(), config.InitialTokenCount)
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &TokenBucket{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (tb *TokenBucket) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return tb.decide(ctx, key)
}
