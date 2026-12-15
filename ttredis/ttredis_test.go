package ttredis

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// Helpers shared by every test file.

// fakeRedis is an in-memory Redis whose clock only moves when told to.
type fakeRedis struct {
	*miniredis.Miniredis
	client *redis.Client
	now    time.Time
}

func newFakeRedis(t *testing.T) *fakeRedis {
	t.Helper()
	m := miniredis.RunT(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m.SetTime(now)

	client := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { client.Close() })

	return &fakeRedis{Miniredis: m, client: client, now: now}
}

// advance moves the clock forward by d, for TIME and for key expiry.
func (r *fakeRedis) advance(d time.Duration) {
	r.now = r.now.Add(d)
	r.SetTime(r.now)
	r.FastForward(d)
}

// must returns v, or panics if err is not nil. Only for inputs known to be valid.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// checkErr fails t unless err matches every error in want.
func checkErr(t *testing.T, err error, want ...error) {
	t.Helper()
	for _, w := range want {
		if !errors.Is(err, w) {
			t.Errorf("got error %v, want it to include %v", err, w)
		}
	}
}

// decide calls l.Decide for key and fails t on an error.
func decide(t *testing.T, l traintracks.KeyedLimiter, key string) traintracks.Decision {
	t.Helper()
	d, err := l.Decide(t.Context(), key)
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	return d
}

// allowN calls Decide n times for key and returns how many were allowed.
func allowN(t *testing.T, l traintracks.KeyedLimiter, key string, n int) int {
	t.Helper()
	allowed := 0
	for range n {
		if decide(t, l, key).Allowed {
			allowed++
		}
	}
	return allowed
}

// checkDenied fails t unless d is a denial with a RetryAfter of want.
func checkDenied(t *testing.T, d traintracks.Decision, want time.Duration) {
	t.Helper()
	if d.Allowed {
		t.Fatal("allowed, want denied")
	}
	if d.RetryAfter != want {
		t.Errorf("RetryAfter = %s, want %s", d.RetryAfter, want)
	}
}

// Every limiter

// limiters builds each algorithm with room for 10 requests at once.
// forget is how long until a client that made 1 request is forgotten.
var limiters = []struct {
	name   string
	build  func(client redis.Scripter, name string) (traintracks.KeyedLimiter, error)
	forget time.Duration
}{
	{"FixedWindow", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewFixedWindow(c, n, traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 10})
	}, time.Minute},
	{"TokenBucket", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewTokenBucket(c, n, traintracks.TokenBucketConfig{Capacity: 10, RefillRate: 1, InitialTokenCount: 10})
	}, time.Second}, // 1 token to refill
	{"LeakyBucket", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewLeakyBucket(c, n, traintracks.LeakyBucketConfig{Capacity: 10, LeakRate: 1})
	}, time.Second}, // 1 unit to drain
	{"SlidingWindow", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewSlidingWindow(c, n, traintracks.SlidingWindowConfig{Window: time.Minute, Capacity: 10})
	}, time.Minute},
	{"SlidingWindowCounter", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewSlidingWindowCounter(c, n, traintracks.SlidingWindowCounterConfig{Window: time.Minute, Capacity: 10})
	}, 2 * time.Minute}, // until the count stops fading
	{"TrafficLight", func(c redis.Scripter, n string) (traintracks.KeyedLimiter, error) {
		return NewTrafficLight(c, n, traintracks.TrafficLightConfig{Capacity: 10, GreenTime: 10 * time.Second, RedTime: 20 * time.Second})
	}, 30 * time.Second}, // one full cycle
}

func TestEachClientHasItsOwnLimit(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			l := must(tc.build(r.client, "api"))

			if got := allowN(t, l, "alice", 11); got != 10 {
				t.Errorf("alice: %d allowed, want 10", got)
			}
			if d := decide(t, l, "alice"); d.Allowed || d.RetryAfter <= 0 {
				t.Errorf("alice over the limit: got %+v, want denied with a RetryAfter", d)
			}
			if got := allowN(t, l, "bob", 10); got != 10 {
				t.Errorf("bob: %d allowed, want 10", got)
			}
		})
	}
}

// Two limiters with different names don't share counts, even for the same key.
func TestNamesAreSeparate(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			login := must(tc.build(r.client, "login"))
			api := must(tc.build(r.client, "api"))

			allowN(t, login, "alice", 10)
			if got := allowN(t, api, "alice", 10); got != 10 {
				t.Errorf("api: %d allowed, want 10", got)
			}
		})
	}
}

// Many servers asking at once still allow exactly the limit: each script runs atomically.
func TestConcurrent(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			l := must(tc.build(r.client, "api"))

			var allowed atomic.Int64
			var wg sync.WaitGroup
			for range 100 {
				wg.Go(func() {
					if d, err := l.Decide(t.Context(), "alice"); err == nil && d.Allowed {
						allowed.Add(1)
					}
				})
			}
			wg.Wait()

			if got := allowed.Load(); got != 10 {
				t.Errorf("%d allowed, want 10", got)
			}
		})
	}
}

// A client's key expires once its state no longer matters, so Redis memory doesn't grow forever.
func TestForgetsIdleClients(t *testing.T) {
	const key = "traintracks:api:alice"
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			l := must(tc.build(r.client, "api"))
			decide(t, l, "alice")

			r.advance(tc.forget - 10*time.Millisecond)
			if !r.Exists(key) {
				t.Fatal("forgotten too early")
			}
			r.advance(20 * time.Millisecond)
			if r.Exists(key) {
				t.Error("still remembered after it no longer matters")
			}
		})
	}
}

func TestRedisDown(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			l := must(tc.build(r.client, "api"))
			r.Close()

			if _, err := l.Decide(t.Context(), "alice"); err == nil {
				t.Error("got nil error with Redis down")
			}
		})
	}
}

func TestNilClientAndEmptyName(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.build(nil, "")
			checkErr(t, err, ErrNilClient, ErrEmptyName)
		})
	}
}

func TestColonInName(t *testing.T) {
	for _, tc := range limiters {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRedis(t)
			_, err := tc.build(r.client, "api:login")
			checkErr(t, err, ErrColonInName)
		})
	}
}

func TestFromMicros(t *testing.T) {
	tests := []struct {
		us   int64
		want time.Duration
	}{
		{0, 0},
		{1500, 1500 * time.Microsecond},
		{math.MaxInt64 / 1000, math.MaxInt64 / 1000 * time.Microsecond}, // largest that fits
		{math.MaxInt64/1000 + 1, math.MaxInt64},                         // would overflow
		{math.MaxInt64, math.MaxInt64},
	}
	for _, tt := range tests {
		if got := fromMicros(tt.us); got != tt.want {
			t.Errorf("fromMicros(%d) = %d, want %d", tt.us, got, tt.want)
		}
	}
}
