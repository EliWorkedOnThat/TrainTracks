package ttredis

import (
	"context"
	_ "embed"
	"errors"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

//go:embed trafficlight.lua
var trafficLightLua string

var trafficLightScript = redis.NewScript(trafficLightLua)

// TrafficLight is a traffic light rate limiter that keeps its state in
// Redis. Each client's first green phase starts at its first request.
// Safe for concurrent use, also from many servers at once.
type TrafficLight struct {
	limiter
}

// NewTrafficLight returns a TrafficLight that stores its state in client, under keys
// starting with "traintracks:<name>:", or an error if any input is invalid.
// Give each limiter its own name; it must not contain ":".
func NewTrafficLight(client redis.Scripter, name string, config traintracks.TrafficLightConfig) (*TrafficLight, error) {
	l, err := newLimiter(client, name, trafficLightScript, config.Capacity, micros(config.GreenTime), micros(config.RedTime))
	if err := errors.Join(config.Validate(), err); err != nil {
		return nil, err
	}
	return &TrafficLight{l}, nil
}

// Decide reports whether the client identified by key may proceed, and if
// not, how long until it may. It returns an error if Redis fails.
func (tl *TrafficLight) Decide(ctx context.Context, key string) (traintracks.Decision, error) {
	return tl.decide(ctx, key)
}
