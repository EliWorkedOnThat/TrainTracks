package ttredis

import (
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Config

func TestTrafficLightConfig(t *testing.T) {
	_, err := NewTrafficLight(nil, "", traintracks.TrafficLightConfig{})
	checkErr(t, err, ErrNilClient, ErrEmptyName, traintracks.ErrInvalidCapacity,
		traintracks.ErrInvalidGreenTime, traintracks.ErrInvalidRedTime)
}

// Behavior

func TestTrafficLight(t *testing.T) {
	r := newFakeRedis(t)
	tl := must(NewTrafficLight(r.client, "api", traintracks.TrafficLightConfig{
		Capacity: 2, GreenTime: 10 * time.Second, RedTime: 20 * time.Second,
	}))

	if got := allowN(t, tl, "alice", 2); got != 2 {
		t.Fatalf("%d allowed, want 2", got)
	}
	checkDenied(t, decide(t, tl, "alice"), 30*time.Second) // used up: wait for the next green

	r.advance(10 * time.Second) // red
	checkDenied(t, decide(t, tl, "alice"), 20*time.Second)

	r.advance(20 * time.Second) // green again
	if got := allowN(t, tl, "alice", 3); got != 2 {
		t.Errorf("next green: %d allowed, want 2", got)
	}
}

// Red rejects even a client that hasn't used its capacity.
func TestTrafficLightRed(t *testing.T) {
	r := newFakeRedis(t)
	tl := must(NewTrafficLight(r.client, "api", traintracks.TrafficLightConfig{
		Capacity: 5, GreenTime: 10 * time.Second, RedTime: 20 * time.Second,
	}))

	decide(t, tl, "alice")
	r.advance(12 * time.Second)
	checkDenied(t, decide(t, tl, "alice"), 18*time.Second)
}
