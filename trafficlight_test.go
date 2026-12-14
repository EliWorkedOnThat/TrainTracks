package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestTrafficLightConfig(t *testing.T) {
	tests := []struct {
		name   string
		config TrafficLightConfig
		want   []error
	}{
		{"valid", TrafficLightConfig{Capacity: 1, GreenTime: time.Second, RedTime: time.Second}, nil},
		{"zero capacity", TrafficLightConfig{Capacity: 0, GreenTime: time.Second, RedTime: time.Second}, []error{ErrInvalidCapacity}},
		{"zero green time", TrafficLightConfig{Capacity: 1, GreenTime: 0, RedTime: time.Second}, []error{ErrInvalidGreenTime}},
		{"negative red time", TrafficLightConfig{Capacity: 1, GreenTime: time.Second, RedTime: -time.Second}, []error{ErrInvalidRedTime}},
		{"cycle overflows", TrafficLightConfig{Capacity: 1, GreenTime: math.MaxInt64, RedTime: 1}, []error{ErrInvalidCycle}},
		{"longest cycle", TrafficLightConfig{Capacity: 1, GreenTime: math.MaxInt64 - 1, RedTime: 1}, nil},
		{"everything wrong", TrafficLightConfig{}, []error{ErrInvalidCapacity, ErrInvalidGreenTime, ErrInvalidRedTime}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewTrafficLight(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

// newTestLight returns a light with 3 requests per cycle: 10s green, 5s red.
func newTestLight() *TrafficLight {
	return must(NewTrafficLight(TrafficLightConfig{Capacity: 3, GreenTime: 10 * time.Second, RedTime: 5 * time.Second}))
}

func TestTrafficLightStartsGreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := newTestLight()

		if got := allowN(tl, 5); got != 3 {
			t.Errorf("allowed %d of 5, want 3", got)
		}
	})
}

func TestTrafficLightRedRejectsAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := newTestLight()

		time.Sleep(10 * time.Second) // red, with all 3 spots unused
		if tl.Allow() {
			t.Error("allowed during red")
		}
	})
}

func TestTrafficLightNextGreenStartsFresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := newTestLight()
		allowN(tl, 3)

		time.Sleep(15 * time.Second) // next cycle
		if got := allowN(tl, 5); got != 3 {
			t.Errorf("allowed %d of 5, want 3", got)
		}
	})
}

// The cycle keeps its schedule even when no requests arrive.
func TestTrafficLightStaysOnSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := newTestLight()

		time.Sleep(42 * time.Second) // 2 cycles + 12s: red
		if tl.Allow() {
			t.Error("allowed at 42s, want red")
		}

		time.Sleep(3 * time.Second) // 45s: 4th cycle starts green
		if !tl.Allow() {
			t.Error("rejected at 45s, want green")
		}
	})
}

// Retry-After

func TestTrafficLightRetryAfter(t *testing.T) {
	t.Run("green but full", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tl := newTestLight()
			allowN(tl, 3)

			time.Sleep(4 * time.Second)
			checkWait(t, tl, 11*time.Second) // until the next green at 15s
		})
	})

	t.Run("red", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tl := newTestLight()

			time.Sleep(12 * time.Second)
			checkWait(t, tl, 3*time.Second)
		})
	})

	t.Run("a later green", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			tl := newTestLight()
			allowN(tl, 3)

			time.Sleep(31 * time.Second) // third cycle, green again
			checkWait(t, tl, 0)
		})
	})
}

// Presets

func TestTrafficLightPresets(t *testing.T) {
	tests := []struct {
		name     string
		preset   Preset
		perCycle int
		green    time.Duration
		red      time.Duration
	}{
		{"Strict", Strict, 10, 30 * time.Second, 30 * time.Second},
		{"Medium", Medium, 60, 50 * time.Second, 10 * time.Second},
		{"Light", Light, 300, 55 * time.Second, 5 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tl := must(NewTrafficLight(TrafficLightPreset(tt.preset)))

				if got := allowN(tl, 1000); got != tt.perCycle {
					t.Errorf("allowed %d, want %d", got, tt.perCycle)
				}

				time.Sleep(tt.green)
				if tl.Allow() {
					t.Errorf("allowed after %v, want red", tt.green)
				}

				time.Sleep(tt.red)
				if got := allowN(tl, 1000); got != tt.perCycle {
					t.Errorf("next green: allowed %d, want %d", got, tt.perCycle)
				}
			})
		})
	}
}

// Concurrency

func TestTrafficLightConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tl := must(NewTrafficLight(TrafficLightPreset(Medium)))

		if got := allowConcurrently(tl, 1000); got != 60 {
			t.Errorf("allowed %d of 1000, want 60", got)
		}
	})
}

// Benchmarks

func BenchmarkTrafficLight(b *testing.B) {
	benchLimiter(b,
		// Green for the whole run and never fills up.
		func() Limiter {
			return must(NewTrafficLight(TrafficLightConfig{Capacity: math.MaxInt, GreenTime: time.Hour, RedTime: time.Hour}))
		},
		// Still green, but the only slot is used up before timing.
		func() Limiter {
			tl := must(NewTrafficLight(TrafficLightConfig{Capacity: 1, GreenTime: time.Hour, RedTime: time.Hour}))
			tl.Allow()
			return tl
		},
	)
}

// Fuzz

func FuzzTrafficLight(f *testing.F) {
	f.Add(3, int64(time.Second), int64(time.Second), uint8(20), int64(time.Second/4))  // normal
	f.Add(0, int64(0), int64(-1), uint8(1), int64(0))                                  // invalid
	f.Add(math.MaxInt, int64(math.MaxInt64), int64(math.MaxInt64), uint8(5), int64(0)) // extreme
	f.Add(1, int64(1<<62), int64(1<<62), uint8(5), int64(0))                           // green+red overflows

	f.Fuzz(func(t *testing.T, capacity int, green, red int64, requests uint8, gap int64) {
		config := TrafficLightConfig{
			Capacity:  capacity,
			GreenTime: time.Duration(green),
			RedTime:   time.Duration(red),
		}
		tl, err := NewTrafficLight(config)
		if (err == nil) != (tl != nil) {
			t.Fatalf("%+v: got limiter %v and error %v", config, tl, err)
		}
		if err != nil {
			return
		}

		fuzzLimiter(t, func() Limiter { return must(NewTrafficLight(config)) }, capacity, requests, gap)
	})
}
