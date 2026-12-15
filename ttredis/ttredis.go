// Package ttredis provides TrainTracks rate limiters that keep their state
// in Redis, so every server running your app shares one limit per client.
//
// Each limiter handles every client: pass the client's key to Decide.
// The rules match the in-memory limiters in package traintracks, and the
// configs and their validation are the same.
package ttredis

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

// Errors returned by the constructors. Config errors come from package
// traintracks (ErrInvalidCapacity, ...). Check with errors.Is.
var (
	ErrNilClient   = errors.New("ttredis: client must not be nil")
	ErrEmptyName   = errors.New("ttredis: name must not be empty")
	ErrColonInName = errors.New("ttredis: name must not contain ':'")
)

// Compile-time checks that each limiter satisfies traintracks.KeyedLimiter.
var (
	_ traintracks.KeyedLimiter = (*FixedWindow)(nil)
	_ traintracks.KeyedLimiter = (*TokenBucket)(nil)
	_ traintracks.KeyedLimiter = (*LeakyBucket)(nil)
	_ traintracks.KeyedLimiter = (*SlidingWindow)(nil)
	_ traintracks.KeyedLimiter = (*SlidingWindowCounter)(nil)
	_ traintracks.KeyedLimiter = (*TrafficLight)(nil)
)

// limiter is the part every Redis limiter shares: it runs one script
// for one client key and turns the reply into a Decision.
type limiter struct {
	client redis.Scripter
	prefix string        // "traintracks:<name>:", put before every client key
	script *redis.Script // the algorithm, run inside Redis
	args   []any         // the config, passed to the script as ARGV
}

// newLimiter checks client and name, and returns the shared part.
func newLimiter(client redis.Scripter, name string, script *redis.Script, args ...any) (limiter, error) {
	var errs []error
	if client == nil {
		errs = append(errs, ErrNilClient)
	}
	if name == "" {
		errs = append(errs, ErrEmptyName)
	}
	// A colon would let two names build the same key:
	// "api" + "login:x" and "api:login" + "x".
	if strings.Contains(name, ":") {
		errs = append(errs, ErrColonInName)
	}

	if err := errors.Join(errs...); err != nil {
		return limiter{}, err
	}

	return limiter{
		client: client,
		prefix: "traintracks:" + name + ":",
		script: script,
		args:   args,
	}, nil
}

// decide runs the script for key. Every script replies
// {allowed (1 or 0), microseconds until a retry would be allowed}.
func (l *limiter) decide(ctx context.Context, key string) (traintracks.Decision, error) {
	reply, err := l.script.Run(ctx, l.client, []string{l.prefix + key}, l.args...).Int64Slice()
	if err != nil {
		return traintracks.Decision{}, fmt.Errorf("ttredis: %w", err)
	}
	if len(reply) != 2 {
		return traintracks.Decision{}, fmt.Errorf("ttredis: unexpected script reply %v", reply)
	}

	return traintracks.Decision{
		Allowed:    reply[0] == 1,
		RetryAfter: fromMicros(reply[1]),
	}, nil
}

// fromMicros converts a script's wait to a Duration. Waits too long for a
// Duration (about 292 years) become the longest one instead of overflowing.
func fromMicros(us int64) time.Duration {
	if us > math.MaxInt64/int64(time.Microsecond) {
		return math.MaxInt64
	}
	return time.Duration(us) * time.Microsecond
}

// micros converts d to whole microseconds for a script, at least 1.
func micros(d time.Duration) int64 {
	return max(d.Microseconds(), 1)
}
