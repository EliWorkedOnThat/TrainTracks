package traintracks

import "time"

// Preset is a ready-made strength for an algorithm's config.
type Preset int

const (
	Strict Preset = iota + 1 // ~10 requests/min
	Medium                   // ~60 requests/min
	Light                    // ~300 requests/min
)

// FixedWindowPreset returns a ready-made config, or the zero config if p is unknown.
func FixedWindowPreset(p Preset) FixedWindowConfig {
	switch p {
	case Strict:
		return FixedWindowConfig{Timeframe: time.Minute, Capacity: 10}

	case Medium:
		return FixedWindowConfig{Timeframe: time.Minute, Capacity: 60}

	case Light:
		return FixedWindowConfig{Timeframe: time.Minute, Capacity: 300}
	}
	return FixedWindowConfig{}
}

// TokenBucketPreset returns a ready-made config, or the zero config if p is unknown.
func TokenBucketPreset(p Preset) TokenBucketConfig {
	switch p {
	case Strict:
		return TokenBucketConfig{Capacity: 5, RefillRate: 10.0 / 60, InitialTokenCount: 5, CooldownDuration: 30 * time.Second}

	case Medium:
		return TokenBucketConfig{Capacity: 20, RefillRate: 1, InitialTokenCount: 20}

	case Light:
		return TokenBucketConfig{Capacity: 50, RefillRate: 5, InitialTokenCount: 50}
	}
	return TokenBucketConfig{}
}

// LeakyBucketPreset returns a ready-made config, or the zero config if p is unknown.
func LeakyBucketPreset(p Preset) LeakyBucketConfig {
	switch p {
	case Strict:
		return LeakyBucketConfig{Capacity: 5, LeakRate: 10.0 / 60}

	case Medium:
		return LeakyBucketConfig{Capacity: 20, LeakRate: 1}

	case Light:
		return LeakyBucketConfig{Capacity: 50, LeakRate: 5}
	}
	return LeakyBucketConfig{}
}

// SlidingWindowPreset returns a ready-made config, or the zero config if p is unknown.
func SlidingWindowPreset(p Preset) SlidingWindowConfig {
	switch p {
	case Strict:
		return SlidingWindowConfig{Window: time.Minute, Capacity: 10}

	case Medium:
		return SlidingWindowConfig{Window: time.Minute, Capacity: 60}

	case Light:
		return SlidingWindowConfig{Window: time.Minute, Capacity: 300}
	}
	return SlidingWindowConfig{}
}

// SlidingWindowCounterPreset returns a ready-made config, or the zero config if p is unknown.
func SlidingWindowCounterPreset(p Preset) SlidingWindowCounterConfig {
	switch p {
	case Strict:
		return SlidingWindowCounterConfig{Window: time.Minute, Capacity: 10}

	case Medium:
		return SlidingWindowCounterConfig{Window: time.Minute, Capacity: 60}

	case Light:
		return SlidingWindowCounterConfig{Window: time.Minute, Capacity: 300}
	}
	return SlidingWindowCounterConfig{}
}

// TrafficLightPreset returns a ready-made config, or the zero config if p is unknown.
func TrafficLightPreset(p Preset) TrafficLightConfig {
	switch p {
	case Strict:
		return TrafficLightConfig{Capacity: 10, GreenTime: 30 * time.Second, RedTime: 30 * time.Second}

	case Medium:
		return TrafficLightConfig{Capacity: 60, GreenTime: 50 * time.Second, RedTime: 10 * time.Second}

	case Light:
		return TrafficLightConfig{Capacity: 300, GreenTime: 55 * time.Second, RedTime: 5 * time.Second}
	}
	return TrafficLightConfig{}
}
