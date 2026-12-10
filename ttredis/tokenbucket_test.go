package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestTokenBucketConfig(t *testing.T) {
	_, err := NewTokenBucket(nil, "", traintracks.TokenBucketConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity, traintracks.ErrInvalidRefillRate)
}

// Behavior

func TestTokenBucket(t *testing.T) {
	r := newFakeRedis(t)
	tb := must(NewTokenBucket(r.client, "api", traintracks.TokenBucketConfig{Capacity: 2, RefillRate: 4, InitialTokenCount: 2}))

	if got := allowN(t, tb, "alice", 2); got != 2 {
		t.Fatalf("%d allowed, want 2", got)
	}
	d := decide(t, tb, "alice")
	checkDenied(t, d, 250*time.Millisecond+time.Microsecond) // 1 token at 4/s, +1µs margin

	r.advance(d.RetryAfter)
	if !decide(t, tb, "alice").Allowed {
		t.Error("denied after waiting RetryAfter")
	}
}

func TestTokenBucketStartsWithInitialTokens(t *testing.T) {
	r := newFakeRedis(t)
	tb := must(NewTokenBucket(r.client, "api", traintracks.TokenBucketConfig{Capacity: 10, RefillRate: 1, InitialTokenCount: 3}))

	if got := allowN(t, tb, "alice", 10); got != 3 {
		t.Errorf("%d allowed, want 3", got)
	}
}

func TestTokenBucketCooldown(t *testing.T) {
	r := newFakeRedis(t)
	tb := must(NewTokenBucket(r.client, "api", traintracks.TokenBucketConfig{
		Capacity: 1, RefillRate: 1, InitialTokenCount: 1, CooldownDuration: 10 * time.Second,
	}))

	decide(t, tb, "alice")
	checkDenied(t, decide(t, tb, "alice"), 10*time.Second) // ran out: cooldown starts

	r.advance(5 * time.Second) // refilled, but still cooling down
	checkDenied(t, decide(t, tb, "alice"), 5*time.Second)

	r.advance(5 * time.Second) // the rejection above didn't extend it
	if !decide(t, tb, "alice").Allowed {
		t.Error("denied after the cooldown ended")
	}
}
