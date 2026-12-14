package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestLeakyBucketConfig(t *testing.T) {
	tests := []struct {
		name   string
		config LeakyBucketConfig
		want   []error
	}{
		{"valid", LeakyBucketConfig{Capacity: 5, LeakRate: 1}, nil},
		{"zero capacity", LeakyBucketConfig{Capacity: 0, LeakRate: 1}, []error{ErrInvalidCapacity}},
		{"capacity below 1", LeakyBucketConfig{Capacity: 0.5, LeakRate: 1}, []error{ErrInvalidCapacity}},
		{"NaN capacity", LeakyBucketConfig{Capacity: math.NaN(), LeakRate: 1}, []error{ErrInvalidCapacity}},
		{"zero leak rate", LeakyBucketConfig{Capacity: 5, LeakRate: 0}, []error{ErrInvalidLeakRate}},
		{"infinite leak rate", LeakyBucketConfig{Capacity: 5, LeakRate: math.Inf(1)}, []error{ErrInvalidLeakRate}},
		{"everything wrong", LeakyBucketConfig{}, []error{ErrInvalidCapacity, ErrInvalidLeakRate}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewLeakyBucket(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestLeakyBucketStartsEmpty(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lb := must(NewLeakyBucket(LeakyBucketConfig{Capacity: 3, LeakRate: 1}))

		if got := allowN(lb, 5); got != 3 {
			t.Errorf("allowed %d of 5, want a burst of 3", got)
		}
	})
}

func TestLeakyBucketDrains(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lb := must(NewLeakyBucket(LeakyBucketConfig{Capacity: 4, LeakRate: 2}))
		allowN(lb, 4)

		time.Sleep(500 * time.Millisecond) // 1 unit drained
		if got := allowN(lb, 5); got != 1 {
			t.Errorf("after 0.5s: allowed %d, want 1", got)
		}

		time.Sleep(time.Hour) // never drains below empty
		if got := allowN(lb, 10); got != 4 {
			t.Errorf("after 1h: allowed %d, want 4", got)
		}
	})
}

// Retry-After

func TestLeakyBucketRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lb := must(NewLeakyBucket(LeakyBucketConfig{LeakRate: 1, Capacity: 3}))
		checkWait(t, lb, 0)
		allowN(lb, 2) // full: level 3

		time.Sleep(500 * time.Millisecond)     // level 2.5
		checkWait(t, lb, 500*time.Millisecond) // until level 2, room for 1
	})
}

// Presets

func TestLeakyBucketPresets(t *testing.T) {
	tests := []struct {
		name    string
		preset  Preset
		burst   int
		oneUnit time.Duration // time to drain one unit
	}{
		{"Strict", Strict, 5, 6 * time.Second},
		{"Medium", Medium, 20, time.Second},
		{"Light", Light, 50, 200 * time.Millisecond},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				lb := must(NewLeakyBucket(LeakyBucketPreset(tt.preset)))

				if got := allowN(lb, 1000); got != tt.burst {
					t.Errorf("burst %d, want %d", got, tt.burst)
				}

				time.Sleep(tt.oneUnit)
				if got := allowN(lb, 1000); got != 1 {
					t.Errorf("after %v: allowed %d, want 1", tt.oneUnit, got)
				}
			})
		})
	}
}

// Concurrency

func TestLeakyBucketConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lb := must(NewLeakyBucket(LeakyBucketPreset(Medium)))

		if got := allowConcurrently(lb, 1000); got != 20 {
			t.Errorf("allowed %d of 1000, want 20", got)
		}
	})
}

// Benchmarks

func BenchmarkLeakyBucket(b *testing.B) {
	benchLimiter(b,
		// Holds more than a run can pour in.
		func() Limiter {
			return must(NewLeakyBucket(LeakyBucketConfig{LeakRate: 1, Capacity: math.MaxInt}))
		},
		// Filled before timing, and drains one unit per ~30 years.
		func() Limiter {
			lb := must(NewLeakyBucket(LeakyBucketConfig{LeakRate: 1e-9, Capacity: 1}))
			lb.Allow()
			return lb
		},
	)
}

// Fuzz

func FuzzLeakyBucket(f *testing.F) {
	f.Add(1.0, 5.0, uint8(20), int64(time.Second/10))  // normal
	f.Add(0.0, math.Inf(1), uint8(1), int64(0))        // invalid
	f.Add(1e-300, math.MaxFloat64, uint8(5), int64(0)) // extreme

	f.Fuzz(func(t *testing.T, rate, capacity float64, requests uint8, gap int64) {
		config := LeakyBucketConfig{LeakRate: rate, Capacity: capacity}
		lb, err := NewLeakyBucket(config)
		if (err == nil) != (lb != nil) {
			t.Fatalf("%+v: got limiter %v and error %v", config, lb, err)
		}
		if err != nil {
			return
		}

		fuzzLimiter(t, func() Limiter { return must(NewLeakyBucket(config)) }, int(min(capacity, 1e6)), requests, gap)
	})
}
