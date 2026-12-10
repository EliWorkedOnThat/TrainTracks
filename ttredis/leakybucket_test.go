package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestLeakyBucketConfig(t *testing.T) {
	_, err := NewLeakyBucket(nil, "", traintracks.LeakyBucketConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity, traintracks.ErrInvalidLeakRate)
}

// Behavior

func TestLeakyBucket(t *testing.T) {
	r := newFakeRedis(t)
	lb := must(NewLeakyBucket(r.client, "api", traintracks.LeakyBucketConfig{Capacity: 2, LeakRate: 4}))

	if got := allowN(t, lb, "alice", 2); got != 2 {
		t.Fatalf("%d allowed, want 2", got)
	}
	d := decide(t, lb, "alice")
	checkDenied(t, d, 250*time.Millisecond+time.Microsecond) // 1 unit at 4/s, +1µs margin

	r.advance(d.RetryAfter)
	if !decide(t, lb, "alice").Allowed {
		t.Error("denied after waiting RetryAfter")
	}
	if decide(t, lb, "alice").Allowed {
		t.Error("allowed past capacity")
	}
}
