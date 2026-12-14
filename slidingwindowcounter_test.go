package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestSlidingWindowCounterConfig(t *testing.T) {
	tests := []struct {
		name   string
		config SlidingWindowCounterConfig
		want   []error
	}{
		{"valid", SlidingWindowCounterConfig{Window: time.Second, Capacity: 1}, nil},
		{"negative window", SlidingWindowCounterConfig{Window: -time.Second, Capacity: 1}, []error{ErrInvalidTimeframe}},
		{"negative capacity", SlidingWindowCounterConfig{Window: time.Second, Capacity: -1}, []error{ErrInvalidCapacity}},
		{"everything wrong", SlidingWindowCounterConfig{}, []error{ErrInvalidTimeframe, ErrInvalidCapacity}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewSlidingWindowCounter(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestSlidingWindowCounterLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		swc := must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: time.Minute, Capacity: 3}))

		if got := allowN(swc, 5); got != 3 {
			t.Errorf("allowed %d of 5, want 3", got)
		}
	})
}

// Halfway into a window, half of the previous window still counts.
func TestSlidingWindowCounterWeightsPreviousWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		swc := must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: 10 * time.Second, Capacity: 10}))
		allowN(swc, 10)

		time.Sleep(15 * time.Second) // estimate: 10 * 0.5 = 5
		if got := allowN(swc, 20); got != 5 {
			t.Errorf("allowed %d, want 5", got)
		}
	})
}

func TestSlidingWindowCounterForgetsAfterTwoWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		swc := must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: 10 * time.Second, Capacity: 10}))
		allowN(swc, 10)

		time.Sleep(20 * time.Second)
		if got := allowN(swc, 20); got != 10 {
			t.Errorf("allowed %d, want 10", got)
		}
	})
}

// Unlike the fixed window, no 2x burst across a boundary.
func TestSlidingWindowCounterNoBoundaryBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		swc := must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: time.Minute, Capacity: 3}))

		time.Sleep(59 * time.Second)
		allowN(swc, 3)
		time.Sleep(time.Second)

		if got := allowN(swc, 3); got != 0 {
			t.Errorf("allowed %d more after 1s, want 0", got)
		}
	})
}

// Retry-After

func TestSlidingWindowCounterRetryAfter(t *testing.T) {
	newCounter := func() *SlidingWindowCounter {
		return must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: time.Minute, Capacity: 10}))
	}

	t.Run("current window full", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			swc := newCounter()
			allowN(swc, 10)

			checkWait(t, swc, time.Minute) // until the next window
		})
	})

	t.Run("previous window fading", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			swc := newCounter()
			allowN(swc, 10)

			// 30s into the next window: estimate is 10*0.5 = 5, so 5 more fit.
			time.Sleep(90 * time.Second)
			if got := allowN(swc, 10); got != 5 {
				t.Fatalf("allowed %d, want 5", got)
			}

			checkWait(t, swc, 0) // estimate drops below 10 right after 30s
			// Now 6 this window: room for 1 more once 10*(1 - t/60) < 4, at t = 36s.
			checkWait(t, swc, 6*time.Second)
		})
	})

	t.Run("two windows later", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			swc := newCounter()
			allowN(swc, 10)

			time.Sleep(2 * time.Minute)
			checkWait(t, swc, 0)
		})
	})
}

// Presets

func TestSlidingWindowCounterPresets(t *testing.T) {
	tests := []struct {
		name      string
		preset    Preset
		perMinute int
	}{
		{"Strict", Strict, 10},
		{"Medium", Medium, 60},
		{"Light", Light, 300},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				swc := must(NewSlidingWindowCounter(SlidingWindowCounterPreset(tt.preset)))

				if got := allowN(swc, 1000); got != tt.perMinute {
					t.Errorf("allowed %d, want %d", got, tt.perMinute)
				}

				time.Sleep(2 * time.Minute) // past both counted windows
				if got := allowN(swc, 1000); got != tt.perMinute {
					t.Errorf("later: allowed %d, want %d", got, tt.perMinute)
				}
			})
		})
	}
}

// Concurrency

func TestSlidingWindowCounterConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		swc := must(NewSlidingWindowCounter(SlidingWindowCounterPreset(Medium)))

		if got := allowConcurrently(swc, 1000); got != 60 {
			t.Errorf("allowed %d of 1000, want 60", got)
		}
	})
}

// Benchmarks

func BenchmarkSlidingWindowCounter(b *testing.B) {
	benchLimiter(b,
		// Never fills up, and the window never rolls over during a run.
		func() Limiter {
			return must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: time.Hour, Capacity: math.MaxInt}))
		},
		// The only slot is used up before timing.
		func() Limiter {
			swc := must(NewSlidingWindowCounter(SlidingWindowCounterConfig{Window: time.Hour, Capacity: 1}))
			swc.Allow()
			return swc
		},
	)
}

// Fuzz

func FuzzSlidingWindowCounter(f *testing.F) {
	f.Add(int64(time.Minute), 3, uint8(20), int64(time.Second))              // normal
	f.Add(int64(0), 0, uint8(1), int64(0))                                   // invalid
	f.Add(int64(math.MaxInt64), math.MaxInt, uint8(5), int64(math.MaxInt64)) // extreme
	f.Add(int64(1<<62), 1, uint8(5), int64(0))                               // 2*window overflows

	f.Fuzz(func(t *testing.T, window int64, capacity int, requests uint8, gap int64) {
		config := SlidingWindowCounterConfig{Window: time.Duration(window), Capacity: capacity}
		swc, err := NewSlidingWindowCounter(config)
		if (err == nil) != (swc != nil) {
			t.Fatalf("%+v: got limiter %v and error %v", config, swc, err)
		}
		if err != nil {
			return
		}

		fuzzLimiter(t, func() Limiter { return must(NewSlidingWindowCounter(config)) }, capacity, requests, gap)
	})
}
