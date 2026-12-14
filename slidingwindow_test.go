package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestSlidingWindowConfig(t *testing.T) {
	tests := []struct {
		name   string
		config SlidingWindowConfig
		want   []error
	}{
		{"valid", SlidingWindowConfig{Window: time.Second, Capacity: 1}, nil},
		{"zero window", SlidingWindowConfig{Window: 0, Capacity: 1}, []error{ErrInvalidTimeframe}},
		{"zero capacity", SlidingWindowConfig{Window: time.Second, Capacity: 0}, []error{ErrInvalidCapacity}},
		{"everything wrong", SlidingWindowConfig{}, []error{ErrInvalidTimeframe, ErrInvalidCapacity}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewSlidingWindow(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestSlidingWindowLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowConfig{Window: time.Minute, Capacity: 3}))

		if got := allowN(sw, 5); got != 3 {
			t.Errorf("allowed %d of 5, want 3", got)
		}
	})
}

// Each request frees its spot exactly one Window after it was allowed.
func TestSlidingWindowSlides(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowConfig{Window: 10 * time.Second, Capacity: 2}))

		sw.Allow() // 0s
		time.Sleep(5 * time.Second)
		sw.Allow() // 5s
		if sw.Allow() {
			t.Fatal("allowed a 3rd request at 5s")
		}

		time.Sleep(5 * time.Second) // 10s: the 0s request expires
		if got := allowN(sw, 5); got != 1 {
			t.Errorf("at 10s: allowed %d, want 1", got)
		}

		time.Sleep(5 * time.Second) // 15s: the 5s request expires
		if got := allowN(sw, 5); got != 1 {
			t.Errorf("at 15s: allowed %d, want 1", got)
		}
	})
}

// Unlike the fixed window, no 2x burst across a boundary.
func TestSlidingWindowNoBoundaryBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowConfig{Window: time.Minute, Capacity: 3}))

		time.Sleep(59 * time.Second)
		allowN(sw, 3)
		time.Sleep(time.Second)

		if got := allowN(sw, 3); got != 0 {
			t.Errorf("allowed %d more after 1s, want 0", got)
		}
	})
}

// Rejected requests aren't stored, so the log never grows past Capacity.
func TestSlidingWindowLogStaysSmall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowConfig{Window: 10 * time.Second, Capacity: 2}))

		allowN(sw, 100)
		if len(sw.requests) != 2 {
			t.Errorf("log holds %d times, want 2", len(sw.requests))
		}

		time.Sleep(10 * time.Second)
		if got := allowN(sw, 5); got != 2 {
			t.Errorf("after the window: allowed %d, want 2", got)
		}
	})
}

// Retry-After

func TestSlidingWindowRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowConfig{Capacity: 2, Window: time.Minute}))
		checkWait(t, sw, 0) // at 0s

		time.Sleep(10 * time.Second)
		sw.Allow() // at 10s, now full

		checkWait(t, sw, 50*time.Second) // until 0s expires; allowed at 60s
		checkWait(t, sw, 10*time.Second) // until 10s expires
	})
}

// Presets

func TestSlidingWindowPresets(t *testing.T) {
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
				sw := must(NewSlidingWindow(SlidingWindowPreset(tt.preset)))

				if got := allowN(sw, 1000); got != tt.perMinute {
					t.Errorf("allowed %d, want %d", got, tt.perMinute)
				}

				time.Sleep(time.Minute)
				if got := allowN(sw, 1000); got != tt.perMinute {
					t.Errorf("next minute: allowed %d, want %d", got, tt.perMinute)
				}
			})
		})
	}
}

// Concurrency

func TestSlidingWindowConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sw := must(NewSlidingWindow(SlidingWindowPreset(Medium)))

		if got := allowConcurrently(sw, 1000); got != 60 {
			t.Errorf("allowed %d of 1000, want 60", got)
		}
	})
}

// Benchmarks

func BenchmarkSlidingWindow(b *testing.B) {
	benchLimiter(b,
		// Never fills up. The short window makes old times expire as new
		// ones arrive, like real traffic, instead of growing the log forever.
		func() Limiter {
			return must(NewSlidingWindow(SlidingWindowConfig{Capacity: math.MaxInt, Window: time.Millisecond}))
		},
		// The only slot is used up before timing.
		func() Limiter {
			sw := must(NewSlidingWindow(SlidingWindowConfig{Capacity: 1, Window: time.Hour}))
			sw.Allow()
			return sw
		},
	)
}

// Fuzz

func FuzzSlidingWindow(f *testing.F) {
	f.Add(int64(time.Minute), 3, uint8(20), int64(time.Second))              // normal
	f.Add(int64(0), 0, uint8(1), int64(0))                                   // invalid
	f.Add(int64(math.MaxInt64), math.MaxInt, uint8(5), int64(math.MaxInt64)) // extreme

	f.Fuzz(func(t *testing.T, window int64, capacity int, requests uint8, gap int64) {
		config := SlidingWindowConfig{Window: time.Duration(window), Capacity: capacity}
		sw, err := NewSlidingWindow(config)
		if (err == nil) != (sw != nil) {
			t.Fatalf("%+v: got limiter %v and error %v", config, sw, err)
		}
		if err != nil {
			return
		}

		fuzzLimiter(t, func() Limiter { return must(NewSlidingWindow(config)) }, capacity, requests, gap)
	})
}
