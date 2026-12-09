package traintracks

import "testing"

// Unknown presets

// An unknown preset returns the zero config, which every constructor rejects.
func TestUnknownPresets(t *testing.T) {
	for _, p := range []Preset{0, -1, Light + 1} {
		if FixedWindowPreset(p) != (FixedWindowConfig{}) ||
			TokenBucketPreset(p) != (TokenBucketConfig{}) ||
			LeakyBucketPreset(p) != (LeakyBucketConfig{}) ||
			SlidingWindowPreset(p) != (SlidingWindowConfig{}) ||
			SlidingWindowCounterPreset(p) != (SlidingWindowCounterConfig{}) ||
			TrafficLightPreset(p) != (TrafficLightConfig{}) {
			t.Errorf("Preset(%d): want the zero config from every preset func", p)
		}

		if _, err := NewFixedWindow(FixedWindowPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewFixedWindow accepted it", p)
		}
		if _, err := NewTokenBucket(TokenBucketPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewTokenBucket accepted it", p)
		}
		if _, err := NewLeakyBucket(LeakyBucketPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewLeakyBucket accepted it", p)
		}
		if _, err := NewSlidingWindow(SlidingWindowPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewSlidingWindow accepted it", p)
		}
		if _, err := NewSlidingWindowCounter(SlidingWindowCounterPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewSlidingWindowCounter accepted it", p)
		}
		if _, err := NewTrafficLight(TrafficLightPreset(p)); err == nil {
			t.Errorf("Preset(%d): NewTrafficLight accepted it", p)
		}
	}
}
