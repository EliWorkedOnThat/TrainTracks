package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestSlidingWindowConfig(t *testing.T) {
	_, err := NewSlidingWindow(nil, "", traintracks.SlidingWindowConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity, traintracks.ErrInvalidTimeframe)
}

// Behavior

func TestSlidingWindow(t *testing.T) {
	r := newFakeRedis(t)
	sw := must(NewSlidingWindow(r.client, "api", traintracks.SlidingWindowConfig{Window: time.Minute, Capacity: 2}))

	decide(t, sw, "alice") // at 0s
	r.advance(30 * time.Second)
	decide(t, sw, "alice") // at 30s

	r.advance(10 * time.Second)
	checkDenied(t, decide(t, sw, "alice"), 20*time.Second) // until the 0s request is a minute old

	r.advance(20 * time.Second)
	if !decide(t, sw, "alice").Allowed {
		t.Error("denied after the oldest request expired")
	}
	checkDenied(t, decide(t, sw, "alice"), 30*time.Second) // until the 30s request expires
}
