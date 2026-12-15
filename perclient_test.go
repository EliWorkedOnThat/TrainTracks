package traintracks

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// onePerHour builds a limiter that allows a single request per hour.
func onePerHour() Limiter {
	return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: 1}))
}

// Config

func TestPerClientConfig(t *testing.T) {
	tests := []struct {
		name   string
		config PerClientConfig
		want   []error
	}{
		{"valid", PerClientConfig{NewLimiter: onePerHour}, nil},
		{"nil NewLimiter", PerClientConfig{}, []error{ErrNilNewLimiter}},
		{"negative idle timeout", PerClientConfig{NewLimiter: onePerHour, IdleTimeout: -time.Second}, []error{ErrInvalidIdleTimeout}},
		{"negative max clients", PerClientConfig{NewLimiter: onePerHour, MaxClients: -1}, []error{ErrInvalidMaxClients}},
		{"everything wrong", PerClientConfig{IdleTimeout: -time.Second, MaxClients: -1}, []error{ErrNilNewLimiter, ErrInvalidIdleTimeout, ErrInvalidMaxClients}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewPerClient(tt.config)
			checkErr(t, err, tt.want...)
		})
	}
}

// Behavior

func TestPerClientKeysAreSeparate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour}))

		if !pc.Allow("alice") || pc.Allow("alice") {
			t.Error("alice: want allowed once, then rejected")
		}
		if !pc.Allow("bob") {
			t.Error("bob was limited by alice's requests")
		}
	})
}

func TestPerClientOneLimiterPerKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		created := 0
		pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter {
			created++
			return onePerHour()
		}}))

		pc.Allow("alice")
		pc.Allow("alice")
		pc.Allow("bob")

		if created != 2 {
			t.Errorf("NewLimiter called %d times, want 2", created)
		}
	})
}

func TestPerClientForgetsIdleClients(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, IdleTimeout: time.Minute}))
		pc.Allow("alice")

		time.Sleep(time.Minute)
		pc.Allow(sameShardKey(pc, "alice")) // runs alice's shard's cleanup

		if hasClient(pc, "alice") {
			t.Error("idle client alice was not removed")
		}
		if !pc.Allow("alice") {
			t.Error("alice did not get a fresh limiter")
		}
	})
}

func TestPerClientKeepsActiveClients(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, IdleTimeout: time.Minute}))
		pc.Allow("alice")

		time.Sleep(50 * time.Second)
		pc.Allow("alice")
		time.Sleep(10 * time.Second) // cleanup runs, alice was seen 10s ago

		if pc.Allow("alice") {
			t.Error("active client alice was reset")
		}
	})
}

func TestPerClientNeverForgetsWithoutIdleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour}))
		pc.Allow("alice")

		time.Sleep(24 * time.Hour)
		pc.Allow("bob")

		if n := clientCount(pc); n != 2 {
			t.Errorf("holds %d clients, want 2", n)
		}
	})
}

func TestPerClientSpreadsClientsAcrossShards(t *testing.T) {
	pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour}))
	for i := range 10_000 {
		pc.Allow(fmt.Sprint("client", i))
	}

	for i := range pc.shards {
		if len(pc.shards[i].clients) == 0 {
			t.Fatalf("shard %d is empty after 10000 clients", i)
		}
	}
}

// Max clients

func TestPerClientMaxClientsRoundsUp(t *testing.T) {
	tests := []struct{ max, perShard int }{
		{0, 0}, {1, 1}, {64, 1}, {65, 2}, {100, 2}, {100_000, 1563},
	}
	for _, tt := range tests {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, MaxClients: tt.max}))
		if pc.maxPerShard != tt.perShard {
			t.Errorf("MaxClients %d: %d per shard, want %d", tt.max, pc.maxPerShard, tt.perShard)
		}
	}
}

func TestPerClientFullShardRejectsNewClients(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, MaxClients: 1})) // 1 per shard
		pc.Allow("alice")

		newcomer := sameShardKey(pc, "alice")
		if pc.Allow(newcomer) {
			t.Error("new client got in to a full shard")
		}
		if hasClient(pc, newcomer) {
			t.Error("rejected client was stored")
		}
		if pc.Allow("alice") {
			t.Error("alice's limit was reset") // she was evicted and came back fresh
		}
		if !pc.Allow(otherShardKey(pc, "alice")) {
			t.Error("a client in another shard was rejected")
		}
	})
}

func TestPerClientIdleClientsFreeSpace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, MaxClients: 1, IdleTimeout: time.Minute}))
		pc.Allow("alice")

		time.Sleep(time.Minute)
		if !pc.Allow(sameShardKey(pc, "alice")) {
			t.Error("new client rejected after alice went idle")
		}
	})
}

// Shard helpers

// clientCount returns how many clients pc holds across all shards.
func clientCount(pc *PerClient) int {
	n := 0
	for i := range pc.shards {
		s := &pc.shards[i]
		s.mu.Lock()
		n += len(s.clients)
		s.mu.Unlock()
	}
	return n
}

// hasClient reports whether pc holds key.
func hasClient(pc *PerClient, key string) bool {
	s := pc.shardFor(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.clients[key]
	return ok
}

// otherShardKey returns a key that lands in a different shard than key.
func otherShardKey(pc *PerClient, key string) string {
	for i := 0; ; i++ {
		k := fmt.Sprint("other", i)
		if pc.shardFor(k) != pc.shardFor(key) {
			return k
		}
	}
}

// sameShardKey returns a key other than key that lands in key's shard.
func sameShardKey(pc *PerClient, key string) string {
	for i := 0; ; i++ {
		k := fmt.Sprint("other", i)
		if pc.shardFor(k) == pc.shardFor(key) {
			return k
		}
	}
}

// Retry-After

// denyAll has no RetryAfter method, like a user's own Limiter might.
type denyAll struct{}

func (denyAll) Allow() bool { return false }

func TestPerClientRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour}))

		if got := pc.RetryAfter("alice"); got != 0 {
			t.Errorf("unknown client: got %v, want 0", got)
		}

		pc.Allow("alice")
		time.Sleep(time.Minute)
		if got := pc.RetryAfter("alice"); got != 59*time.Minute {
			t.Errorf("got %v, want 59m", got)
		}
		if got := pc.RetryAfter("bob"); got != 0 {
			t.Errorf("other client: got %v, want 0", got)
		}
	})
}

func TestPerClientRetryAfterWithoutMethod(t *testing.T) {
	pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter { return denyAll{} }}))
	pc.Allow("alice")

	if got := pc.RetryAfter("alice"); got != 0 {
		t.Errorf("got %v, want 0", got)
	}
}

// Concurrency

func TestPerClientConcurrent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{
			NewLimiter: func() Limiter { return must(NewFixedWindow(FixedWindowPreset(Medium))) },
		}))

		var alice, bob atomic.Int64
		var wg sync.WaitGroup
		for range 1000 {
			wg.Go(func() {
				if pc.Allow("alice") {
					alice.Add(1)
				}
			})
			wg.Go(func() {
				if pc.Allow("bob") {
					bob.Add(1)
				}
			})
		}
		wg.Wait()

		if alice.Load() != 60 || bob.Load() != 60 {
			t.Errorf("allowed alice %d, bob %d, want 60 each", alice.Load(), bob.Load())
		}
	})
}

// Benchmarks

// benchPerClient builds a PerClient whose limiters never fill up,
// plus n client keys that are already known to it.
func benchPerClient(n int) (*PerClient, []string) {
	pc := must(NewPerClient(PerClientConfig{
		NewLimiter: func() Limiter {
			return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: math.MaxInt}))
		},
	}))

	keys := make([]string, n)
	for i := range keys {
		keys[i] = "client-" + strconv.Itoa(i)
		pc.Allow(keys[i]) // warm up: create the limiter before timing
	}
	return pc, keys
}

func BenchmarkPerClient(b *testing.B) {
	// clients=1 is the wrapper's own cost; bigger maps add cache misses.
	for _, n := range []int{1, 10, 10_000, 1_000_000} {
		b.Run(fmt.Sprintf("clients=%d", n), func(b *testing.B) {
			pc, keys := benchPerClient(n)
			i := 0
			for b.Loop() {
				pc.Allow(keys[i%n])
				i++
			}
			if got := clientCount(pc); got != n {
				b.Fatalf("got %d clients, want %d", got, n)
			}
		})
	}

	// Goroutines only wait on each other when their keys share a shard.
	b.Run("parallel", func(b *testing.B) {
		pc, keys := benchPerClient(10_000)
		b.RunParallel(func(pb *testing.PB) {
			i := 0
			for pb.Next() {
				pc.Allow(keys[i%len(keys)])
				i++
			}
		})
	})
}

// Fuzzing

func FuzzPerClient(f *testing.F) {
	f.Add("alice", "bob", uint8(0))
	f.Add("alice", "alice", uint8(1))
	f.Add("", "\x00", uint8(64))

	f.Fuzz(func(t *testing.T, a, b string, maxClients uint8) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: onePerHour, MaxClients: int(maxClients)}))

		// Rule 1: a new client always gets its first request in.
		if !pc.Allow(a) {
			t.Fatalf("key %q: first request rejected", a)
		}
		// Rule 2: the same key shares one limit.
		if pc.Allow(a) {
			t.Fatalf("key %q: second request allowed", a)
		}
		if pc.RetryAfter(a) <= 0 {
			t.Fatalf("key %q: blocked but RetryAfter is 0", a)
		}
		if a == b {
			return
		}

		// Rule 3: a different key has its own limit, unless its shard is full.
		full := pc.maxPerShard == 1 && pc.shardFor(a) == pc.shardFor(b)
		if got := pc.Allow(b); got == full {
			t.Fatalf("keys %q, %q (shard full=%v): second key allowed=%v", a, b, full, got)
		}
		if n := clientCount(pc); n > 2 {
			t.Fatalf("holding %d clients after 2 keys", n)
		}
	})
}
