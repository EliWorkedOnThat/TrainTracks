package traintracks

import (
	"math"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestTokenBucketConfig(t *testing.T) {
	valid := TokenBucketConfig{Capacity: 5, RefillRate: 1}

	tests := []struct {
		name   string
		change func(c *TokenBucketConfig)
		want   []error
	}{
		{"valid", func(c *TokenBucketConfig) {}, nil},
		{"zero capacity", func(c *TokenBucketConfig) { c.Capacity = 0 }, []error{ErrInvalidCapacity}},
		{"NaN capacity", func(c *TokenBucketConfig) { c.Capacity = math.NaN() }, []error{ErrInvalidCapacity}},
		{"infinite capacity", func(c *TokenBucketConfig) { c.Capacity = math.Inf(1) }, []error{ErrInvalidCapacity}},
		{"zero refill rate", func(c *TokenBucketConfig) { c.RefillRate = 0 }, []error{ErrInvalidRefillRate}},
		{"NaN refill rate", func(c *TokenBucketConfig) { c.RefillRate = math.NaN() }, []error{ErrInvalidRefillRate}},
		{"negative cooldown", func(c *TokenBucketConfig) { c.CooldownDuration = -time.Second }, []error{ErrInvalidCooldown}},
		{"negative initial tokens", func(c *TokenBucketConfig) { c.InitialTokenCount = -1 }, []error{ErrInvalidInitialTokenCount}},
		{"initial tokens above capacity", func(c *TokenBucketConfig) { c.InitialTokenCount = 6 }, []error{ErrInvalidInitialTokenCount}},
		{"everything wrong", func(c *TokenBucketConfig) { *c = TokenBucketConfig{} }, []error{ErrInvalidCapacity, ErrInvalidRefillRate}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := valid
			tt.change(&c)
			_, err := NewTokenBucket(c)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestTokenBucketStartsWithInitialTokens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketConfig{Capacity: 5, RefillRate: 1, InitialTokenCount: 3}))

		if got := allowN(tb, 10); got != 3 {
			t.Errorf("allowed %d of 10, want 3", got)
		}
	})
}

func TestTokenBucketStartsEmptyByDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketConfig{Capacity: 5, RefillRate: 1}))

		if tb.Allow() {
			t.Error("allowed a request with no tokens")
		}
	})
}

func TestTokenBucketRefills(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketConfig{Capacity: 5, RefillRate: 2}))

		time.Sleep(500 * time.Millisecond) // 1 token
		if got := allowN(tb, 5); got != 1 {
			t.Errorf("after 0.5s: allowed %d, want 1", got)
		}

		time.Sleep(time.Hour) // capped at Capacity
		if got := allowN(tb, 10); got != 5 {
			t.Errorf("after 1h: allowed %d, want 5", got)
		}
	})
}

func TestTokenBucketCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketConfig{
			Capacity:          2,
			RefillRate:        1,
			InitialTokenCount: 2,
			CooldownDuration:  5 * time.Second,
		}))

		allowN(tb, 2)
		if tb.Allow() {
			t.Fatal("allowed with no tokens")
		}
		if !tb.InCooldown() || tb.CooldownRemaining() != 5*time.Second {
			t.Fatalf("want a 5s cooldown, got InCooldown=%v remaining=%v", tb.InCooldown(), tb.CooldownRemaining())
		}

		// Tokens refill, but the cooldown still rejects, and rejecting doesn't extend it.
		time.Sleep(3 * time.Second)
		if tb.Allow() {
			t.Error("allowed during cooldown")
		}
		if got := tb.CooldownRemaining(); got != 2*time.Second {
			t.Errorf("remaining %v, want 2s", got)
		}

		time.Sleep(2 * time.Second)
		if tb.InCooldown() {
			t.Error("still in cooldown after it ended")
		}
		if got := allowN(tb, 5); got != 2 {
			t.Errorf("after cooldown: allowed %d, want 2", got)
		}
	})
}

func TestTokenBucketNoCooldownByDefault(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketConfig{Capacity: 1, RefillRate: 1}))

		tb.Allow()
		if tb.InCooldown() || tb.CooldownRemaining() != 0 {
			t.Error("cooldown started with CooldownDuration 0")
		}
	})
}

// Retry-After

// The wait is the longer of the cooldown and refilling one token.
func TestTokenBucketRetryAfter(t *testing.T) {
	tests := []struct {
		name   string
		config TokenBucketConfig
		want   time.Duration
	}{
		{"refill only", TokenBucketConfig{Capacity: 2, RefillRate: 0.5, InitialTokenCount: 2}, 2 * time.Second},
		{"cooldown longer", TokenBucketConfig{Capacity: 2, RefillRate: 0.5, CooldownDuration: 10 * time.Second, InitialTokenCount: 2}, 10 * time.Second},
		{"refill longer", TokenBucketConfig{Capacity: 2, RefillRate: 0.1, CooldownDuration: 3 * time.Second, InitialTokenCount: 2}, 10 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tb := must(NewTokenBucket(tt.config))
				checkWait(t, tb, 0)
				allowN(tb, 2) // out of tokens, starts any cooldown

				checkWait(t, tb, tt.want)
			})
		})
	}
}

// Presets

func TestTokenBucketPresets(t *testing.T) {
	tests := []struct {
		name        string
		preset      Preset
		burst       int
		oneToken    time.Duration // time to refill one token
		hasCooldown bool
	}{
		{"Strict", Strict, 5, 6 * time.Second, true},
		{"Medium", Medium, 20, time.Second, false},
		{"Light", Light, 50, 200 * time.Millisecond, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tb := must(NewTokenBucket(TokenBucketPreset(tt.preset)))

				if got := allowN(tb, tt.burst); got != tt.burst {
					t.Fatalf("starts with %d tokens, want full (%d)", got, tt.burst)
				}

				time.Sleep(tt.oneToken)
				if !tb.Allow() {
					t.Errorf("no token after %v", tt.oneToken)
				}

				if tb.Allow() {
					t.Error("allowed with no tokens")
				}
				if tb.InCooldown() != tt.hasCooldown {
					t.Errorf("InCooldown = %v, want %v", tb.InCooldown(), tt.hasCooldown)
				}
			})
		})
	}
}

// Strict's 30s cooldown is exactly the time to refill all 5 tokens.
func TestTokenBucketStrictCooldownRefillsFully(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketPreset(Strict)))

		allowN(tb, 6) // 5 allowed, the 6th starts the cooldown
		time.Sleep(30 * time.Second)

		if got := allowN(tb, 10); got != 5 {
			t.Errorf("after cooldown: allowed %d, want 5", got)
		}
	})
}

// Concurrency

func TestTokenBucketConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tb := must(NewTokenBucket(TokenBucketPreset(Medium)))

		if got := allowConcurrently(tb, 1000); got != 20 {
			t.Errorf("allowed %d of 1000, want 20", got)
		}
	})
}

// Benchmarks

func BenchmarkTokenBucket(b *testing.B) {
	benchLimiter(b,
		// Starts with more tokens than a run can spend.
		func() Limiter {
			return must(NewTokenBucket(TokenBucketConfig{
				Capacity:          math.MaxInt,
				RefillRate:        1,
				InitialTokenCount: math.MaxInt,
			}))
		},
		// Starts empty and earns one token per ~30 years. No cooldown, so
		// every call takes the "out of tokens" path.
		func() Limiter {
			return must(NewTokenBucket(TokenBucketConfig{
				Capacity:   1,
				RefillRate: 1e-9,
			}))
		},
	)
}
