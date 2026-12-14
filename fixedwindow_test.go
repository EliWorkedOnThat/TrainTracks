package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestFixedWindowConfig(t *testing.T) {
	tests := []struct {
		name   string
		config FixedWindowConfig
		want   []error
	}{
		{"valid", FixedWindowConfig{Timeframe: time.Second, Capacity: 1}, nil},
		{"zero timeframe", FixedWindowConfig{Timeframe: 0, Capacity: 1}, []error{ErrInvalidTimeframe}},
		{"negative timeframe", FixedWindowConfig{Timeframe: -time.Second, Capacity: 1}, []error{ErrInvalidTimeframe}},
		{"zero capacity", FixedWindowConfig{Timeframe: time.Second, Capacity: 0}, []error{ErrInvalidCapacity}},
		{"everything wrong", FixedWindowConfig{}, []error{ErrInvalidTimeframe, ErrInvalidCapacity}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewFixedWindow(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestFixedWindowLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 3}))

		if got := allowN(fw, 5); got != 3 {
			t.Errorf("allowed %d of 5, want 3", got)
		}
	})
}

func TestFixedWindowResets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 3}))
		allowN(fw, 3)

		time.Sleep(time.Minute)

		if got := allowN(fw, 5); got != 3 {
			t.Errorf("after reset: allowed %d of 5, want 3", got)
		}
	})
}

// Windows line up with the creation time, even after skipping several.
func TestFixedWindowStaysAligned(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 1}))

		time.Sleep(50 * time.Second)
		if !fw.Allow() {
			t.Fatal("first request rejected")
		}

		time.Sleep(10 * time.Second) // 1:00, a new window
		if !fw.Allow() {
			t.Error("rejected at the start of the second window")
		}

		time.Sleep(90 * time.Second) // 2:30, window started at 2:00
		fw.Allow()
		time.Sleep(29 * time.Second) // 2:59, same window
		if fw.Allow() {
			t.Error("allowed twice in one window")
		}
	})
}

// Known limitation: up to 2x Capacity across a window boundary.
func TestFixedWindowBoundaryBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 3}))

		time.Sleep(59 * time.Second)
		before := allowN(fw, 3)
		time.Sleep(time.Second)
		after := allowN(fw, 3)

		if before+after != 6 {
			t.Errorf("allowed %d across the boundary, want 6", before+after)
		}
	})
}

// Retry-After

func TestFixedWindowRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 3}))
		checkWait(t, fw, 0)
		allowN(fw, 2) // window full

		time.Sleep(20 * time.Second)
		checkWait(t, fw, 40*time.Second) // until the window ends
	})
}

// Presets

func TestFixedWindowPresets(t *testing.T) {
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
				fw := must(NewFixedWindow(FixedWindowPreset(tt.preset)))

				if got := allowN(fw, 1000); got != tt.perMinute {
					t.Errorf("allowed %d, want %d", got, tt.perMinute)
				}

				time.Sleep(time.Minute)
				if got := allowN(fw, 1000); got != tt.perMinute {
					t.Errorf("next minute: allowed %d, want %d", got, tt.perMinute)
				}
			})
		})
	}
}

// Concurrency

func TestFixedWindowConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fw := must(NewFixedWindow(FixedWindowPreset(Medium)))

		if got := allowConcurrently(fw, 1000); got != 60 {
			t.Errorf("allowed %d of 1000, want 60", got)
		}
	})
}

// Benchmarks

func BenchmarkFixedWindow(b *testing.B) {
	benchLimiter(b,
		// Never fills up, and the window never resets during a run.
		func() Limiter {
			return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: math.MaxInt}))
		},
		// The only slot is used up before timing.
		func() Limiter {
			fw := must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: 1}))
			fw.Allow()
			return fw
		},
	)
}

// Fuzzing

func FuzzFixedWindow(f *testing.F) {
	f.Add(int64(time.Minute), 3, uint8(20), int64(time.Second))              // normal
	f.Add(int64(0), 0, uint8(1), int64(0))                                   // invalid
	f.Add(int64(math.MaxInt64), math.MaxInt, uint8(5), int64(math.MaxInt64)) // extreme

	f.Fuzz(func(t *testing.T, timeframe int64, capacity int, requests uint8, gap int64) {
		config := FixedWindowConfig{
			Timeframe: time.Duration(timeframe),
			Capacity:  capacity,
		}
		fw, err := NewFixedWindow(config)

		// Rule 1: error exactly when the config is invalid.
		wantErr := timeframe <= 0 || capacity <= 0
		if (err != nil) != wantErr {
			t.Fatalf("timeframe=%d capacity=%d: err=%v, wantErr=%v", timeframe, capacity, err, wantErr)
		}
		if err != nil {
			return // nothing more to check on an invalid config
		}

		// Rule 2: capacity is at least 1, so the first request always gets in.
		if !fw.Allow() {
			t.Fatalf("timeframe=%d capacity=%d: first Allow was false", timeframe, capacity)
		}

		// Rule 3: the wait is never negative and never longer than one window.
		wait := fw.RetryAfter()
		if wait < 0 || wait > time.Duration(timeframe) {
			t.Fatalf("timeframe=%d capacity=%d: RetryAfter=%s", timeframe, capacity, wait)
		}

		// Rule 4: RetryAfter tells the truth over many requests.
		fuzzLimiter(t, func() Limiter { return must(NewFixedWindow(config)) }, capacity, requests, gap)
	})
}
