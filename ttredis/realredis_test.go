package ttredis

import (
	"os"
	"strconv"
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/redis/go-redis/v9"
)

// TestRealRedis checks the scripts on a real Redis, using the real clock.
// It runs only when TTREDIS_REDIS_ADDR is set, e.g. "localhost:6379".
func TestRealRedis(t *testing.T) {
	addr := os.Getenv("TTREDIS_REDIS_ADDR")
	if addr == "" {
		t.Skip("TTREDIS_REDIS_ADDR not set")
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { client.Close() })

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
