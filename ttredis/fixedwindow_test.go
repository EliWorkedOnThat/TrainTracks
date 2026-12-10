package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestFixedWindowConfig(t *testing.T) {
	_, err := NewFixedWindow(nil, "", traintracks.FixedWindowConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity, traintracks.ErrInvalidTimeframe)
}

// Behavior

func TestFixedWindow(t *testing.T) {
	r := newFakeRedis(t)
	fw := must(NewFixedWindow(r.client, "api", traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 2}))

	if got := allowN(t, fw, "alice", 2); got != 2 {
		t.Fatalf("%d allowed, want 2", got)
	}
	checkDenied(t, decide(t, fw, "alice"), time.Minute)

	r.advance(15 * time.Second)
	checkDenied(t, decide(t, fw, "alice"), 45*time.Second)

	r.advance(45 * time.Second) // window over
	if got := allowN(t, fw, "alice", 3); got != 2 {
		t.Errorf("new window: %d allowed, want 2", got)
	}
}
