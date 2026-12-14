package ttredis

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

// realRedis connects to the Redis at TTREDIS_REDIS_ADDR, e.g. "localhost:6379",
// or skips tb when it isn't set.
func realRedis(tb testing.TB) *redis.Client {
	addr := os.Getenv("TTREDIS_REDIS_ADDR")
	if addr == "" {
		tb.Skip("TTREDIS_REDIS_ADDR not set")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	tb.Cleanup(func() { client.Close() })
	return client
}

// TestRealRedis checks the scripts on a real Redis, using the real clock.
func TestRealRedis(t *testing.T) {
	client := realRedis(t)

	// Short timings so the test can wait them out for real.
	ms := time.Millisecond
	builds := map[string]func(name string) (traintracks.KeyedLimiter, error){
		"FixedWindow": func(n string) (traintracks.KeyedLimiter, error) {
			return NewFixedWindow(client, n, traintracks.FixedWindowConfig{Timeframe: 300 * ms, Capacity: 10})
		},
		"TokenBucket": func(n string) (traintracks.KeyedLimiter, error) {
			return NewTokenBucket(client, n, traintracks.TokenBucketConfig{Capacity: 10, RefillRate: 10, InitialTokenCount: 10})
		},
		"LeakyBucket": func(n string) (traintracks.KeyedLimiter, error) {
			return NewLeakyBucket(client, n, traintracks.LeakyBucketConfig{Capacity: 10, LeakRate: 10})
		},
		"SlidingWindow": func(n string) (traintracks.KeyedLimiter, error) {
			return NewSlidingWindow(client, n, traintracks.SlidingWindowConfig{Window: 300 * ms, Capacity: 10})
		},
		"SlidingWindowCounter": func(n string) (traintracks.KeyedLimiter, error) {
			return NewSlidingWindowCounter(client, n, traintracks.SlidingWindowCounterConfig{Window: 300 * ms, Capacity: 10})
		},
		"TrafficLight": func(n string) (traintracks.KeyedLimiter, error) {
			return NewTrafficLight(client, n, traintracks.TrafficLightConfig{Capacity: 10, GreenTime: 100 * ms, RedTime: 200 * ms})
		},
	}

	for algo, build := range builds {
		t.Run(algo, func(t *testing.T) {
			t.Parallel()
			name := "test-" + algo + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) // fresh keys each run
			l := must(build(name))

			if got := allowN(t, l, "alice", 10); got != 10 {
				t.Fatalf("%d allowed, want 10", got)
			}
			d := decide(t, l, "alice")
			if d.Allowed || d.RetryAfter <= 0 || d.RetryAfter > 300*ms {
				t.Fatalf("over the limit: got %+v, want denied with 0 < RetryAfter <= 300ms", d)
			}

			ttl := client.PTTL(t.Context(), "traintracks:"+name+":alice").Val()
			if ttl <= 0 {
				t.Errorf("key has no expiry (PTTL %s)", ttl)
			}

			time.Sleep(d.RetryAfter)
			if !decide(t, l, "alice").Allowed {
				t.Error("denied after waiting RetryAfter")
			}
		})
	}
}

// Tiny rates make waits too long for Redis or a Go Duration. The scripts
// must clamp them: no error (which would fail open), a long positive wait,
// and a key that still expires.
func TestRealRedisTinyRates(t *testing.T) {
	client := realRedis(t)

	for _, rate := range []float64{1e-10, 1e-300, 5e-324} { // 5e-324 rounds to 0 per µs
		builds := map[string]func(name string) (traintracks.KeyedLimiter, error){
			"TokenBucket": func(n string) (traintracks.KeyedLimiter, error) {
				return NewTokenBucket(client, n, traintracks.TokenBucketConfig{Capacity: 1, RefillRate: rate, InitialTokenCount: 1})
			},
			"LeakyBucket": func(n string) (traintracks.KeyedLimiter, error) {
				return NewLeakyBucket(client, n, traintracks.LeakyBucketConfig{Capacity: 1, LeakRate: rate})
			},
		}
		for algo, build := range builds {
			t.Run(fmt.Sprintf("%s/%g", algo, rate), func(t *testing.T) {
				name := "test-tiny-" + algo + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
				l := must(build(name))

				if !decide(t, l, "alice").Allowed {
					t.Fatal("first request denied")
				}
				d := decide(t, l, "alice")
				if d.Allowed || d.RetryAfter < 100*365*24*time.Hour {
					t.Fatalf("got %+v, want denied with RetryAfter over 100 years", d)
				}
				if ttl := client.PTTL(t.Context(), "traintracks:"+name+":alice").Val(); ttl <= 0 {
					t.Errorf("key has no expiry (PTTL %s)", ttl)
				}
			})
		}
	}
}

// Benchmarks

// fresh returns a name no earlier run has used, so old keys don't interfere.
func fresh() string {
	return "bench-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// big is more requests than a run makes, yet small enough for Lua's
// float math (math.MaxInt would lose precision in the scripts).
const big = 1 << 30

// benchRedis times Decide for one client that is always allowed, one that
// is always rejected, and many goroutines sharing the allowed path.
func benchRedis(b *testing.B, allowing, rejecting func(c *redis.Client, name string) traintracks.KeyedLimiter) {
	client := realRedis(b)

	b.Run("allow", func(b *testing.B) {
		l := allowing(client, fresh())
		for b.Loop() {
			l.Decide(b.Context(), "alice")
		}
		if d, err := l.Decide(b.Context(), "alice"); err != nil || !d.Allowed {
			b.Fatalf("after the benchmark: got %+v, %v, want allowed", d, err)
		}
	})

	b.Run("reject", func(b *testing.B) {
		l := rejecting(client, fresh())
		l.Decide(b.Context(), "alice") // use up the only slot
		for b.Loop() {
			l.Decide(b.Context(), "alice")
		}
		if d, err := l.Decide(b.Context(), "alice"); err != nil || d.Allowed {
			b.Fatalf("after the benchmark: got %+v, %v, want rejected", d, err)
		}
	})

	// Requests wait on the network, not each other, so many at once
	// share the round trip time.
	b.Run("parallel", func(b *testing.B) {
		l := allowing(client, fresh())
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				l.Decide(b.Context(), "alice")
			}
		})
		if d, err := l.Decide(b.Context(), "alice"); err != nil || !d.Allowed {
			b.Fatalf("after the benchmark: got %+v, %v, want allowed", d, err)
		}
	})
}

// BenchmarkRedisPing is the round trip alone, without a script.
// Subtract it from the others to see what the script costs.
func BenchmarkRedisPing(b *testing.B) {
	client := realRedis(b)
	for b.Loop() {
		client.Ping(b.Context())
	}
}

func BenchmarkRedisFixedWindow(b *testing.B) {
	benchRedis(b,
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewFixedWindow(c, n, traintracks.FixedWindowConfig{Timeframe: time.Hour, Capacity: big}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewFixedWindow(c, n, traintracks.FixedWindowConfig{Timeframe: time.Hour, Capacity: 1}))
		},
	)
}

func BenchmarkRedisTokenBucket(b *testing.B) {
	benchRedis(b,
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewTokenBucket(c, n, traintracks.TokenBucketConfig{Capacity: big, RefillRate: 1, InitialTokenCount: big}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewTokenBucket(c, n, traintracks.TokenBucketConfig{Capacity: 1, RefillRate: 1e-9, InitialTokenCount: 1}))
		},
	)
}

func BenchmarkRedisLeakyBucket(b *testing.B) {
	benchRedis(b,
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewLeakyBucket(c, n, traintracks.LeakyBucketConfig{LeakRate: 1, Capacity: big}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewLeakyBucket(c, n, traintracks.LeakyBucketConfig{LeakRate: 1e-9, Capacity: 1}))
		},
	)
}

func BenchmarkRedisSlidingWindow(b *testing.B) {
	benchRedis(b,
		// Short window, so old times expire instead of growing the list forever.
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewSlidingWindow(c, n, traintracks.SlidingWindowConfig{Window: time.Millisecond, Capacity: big}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewSlidingWindow(c, n, traintracks.SlidingWindowConfig{Window: time.Hour, Capacity: 1}))
		},
	)
}

func BenchmarkRedisSlidingWindowCounter(b *testing.B) {
	benchRedis(b,
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewSlidingWindowCounter(c, n, traintracks.SlidingWindowCounterConfig{Window: time.Hour, Capacity: big}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewSlidingWindowCounter(c, n, traintracks.SlidingWindowCounterConfig{Window: time.Hour, Capacity: 1}))
		},
	)
}

func BenchmarkRedisTrafficLight(b *testing.B) {
	benchRedis(b,
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewTrafficLight(c, n, traintracks.TrafficLightConfig{Capacity: big, GreenTime: time.Hour, RedTime: time.Hour}))
		},
		func(c *redis.Client, n string) traintracks.KeyedLimiter {
			return must(NewTrafficLight(c, n, traintracks.TrafficLightConfig{Capacity: 1, GreenTime: time.Hour, RedTime: time.Hour}))
		},
	)
}
