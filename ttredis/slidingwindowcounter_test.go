package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestSlidingWindowCounterConfig(t *testing.T) {
	_, err := NewSlidingWindowCounter(nil, "", traintracks.SlidingWindowCounterConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity, traintracks.ErrInvalidTimeframe)
}

// Behavior

func TestSlidingWindowCounter(t *testing.T) {
	r := newFakeRedis(t)
	swc := must(NewSlidingWindowCounter(r.client, "api", traintracks.SlidingWindowCounterConfig{Window: time.Minute, Capacity: 10}))

	allowN(t, swc, "alice", 10)
	checkDenied(t, decide(t, swc, "alice"), time.Minute+time.Microsecond) // 1µs into the next window

	// Halfway through the next window, half of the previous 10 still count.
	r.advance(90 * time.Second)
	if got := allowN(t, swc, "alice", 10); got != 5 {
		t.Fatalf("%d allowed, want 5", got)
	}
	d := decide(t, swc, "alice")
	checkDenied(t, d, time.Microsecond) // 5 + 10*0.5 is exactly full; any later fits

	r.advance(d.RetryAfter)
	if !decide(t, swc, "alice").Allowed {
		t.Error("denied after waiting RetryAfter")
	}
}
