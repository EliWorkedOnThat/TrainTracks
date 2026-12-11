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

// Never fills up, so every call is allowed.
func BenchmarkFixedWindowAllow(b *testing.B) {
	fw := must(NewFixedWindow(FixedWindowConfig{
		Timeframe: 30 * time.Second,
		Capacity:  math.MaxInt,
	}))
	for b.Loop() {
		fw.Allow()
	}
}

// The one slot is used up before timing, so every call is rejected.
func BenchmarkFixedWindowReject(b *testing.B) {
	fw := must(NewFixedWindow(FixedWindowConfig{
		Timeframe: 30 * time.Second,
		Capacity:  1,
	}))
	fw.Allow()
	for b.Loop() {
		fw.Allow()
	}
}
