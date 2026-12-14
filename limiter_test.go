package traintracks

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Helpers shared by every test file.

// must returns v, or panics if err is not nil. Only for configs known to be valid.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// checkErr fails t unless err matches every error in want, or is nil when want is empty.
func checkErr(t *testing.T, err error, want ...error) {
	t.Helper()

	if len(want) == 0 {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return
	}

	for _, w := range want {
		if !errors.Is(err, w) {
			t.Errorf("got error %v, want it to include %v", err, w)
		}
	}
}

// allowN calls Allow n times and returns how many were allowed.
func allowN(l Limiter, n int) int {
	allowed := 0
	for range n {
		if l.Allow() {
			allowed++
		}
	}
	return allowed
}

// allowConcurrently calls Allow once from each of n goroutines and returns how many were allowed.
func allowConcurrently(l Limiter, n int) int {
	var allowed atomic.Int64
	var wg sync.WaitGroup

	for range n {
		wg.Go(func() {
			if l.Allow() {
				allowed.Add(1)
			}
		})
	}

	wg.Wait()
	return int(allowed.Load())
}

// checkWait fails t unless l's RetryAfter is want (within 1ms, for float
// rounding) and l allows a request once that long has passed.
// Call inside synctest.Test so the sleep is instant and exact.
func checkWait(t *testing.T, l Limiter, want time.Duration) {
	t.Helper()

	got := l.(RetryAfterer).RetryAfter()
	if got < 0 || got < want-time.Millisecond || got > want+time.Millisecond {
		t.Fatalf("RetryAfter = %v, want %v", got, want)
	}

	time.Sleep(got)
	if !l.Allow() {
		t.Errorf("rejected after waiting RetryAfter (%v)", got)
	}
}

// benchLimiter runs the same three benchmarks for any algorithm, each on a
// fresh limiter. allowing must never run out during a run; rejecting must
// already be used up and stay that way. Both are checked, so a bad config
// fails instead of quietly timing the wrong path.
func benchLimiter(b *testing.B, allowing, rejecting func() Limiter) {
	b.Run("allow", func(b *testing.B) {
		l := allowing()
		for b.Loop() {
			l.Allow()
		}
		if !l.Allow() {
			b.Fatal("ran out during the benchmark: raise the limit")
		}
	})

	b.Run("reject", func(b *testing.B) {
		l := rejecting()
		if l.Allow() {
			b.Fatal("allowed a request: must start used up")
		}
		for b.Loop() {
			l.Allow()
		}
		if l.Allow() {
			b.Fatal("allowed a request after the benchmark: slow the refill")
		}
	})

	b.Run("parallel", func(b *testing.B) {
		l := allowing()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				l.Allow()
			}
		})
		if !l.Allow() {
			b.Fatal("ran out during the benchmark: raise the limit")
		}
	})
}

// fuzzLimiter checks, on a fake clock, that a fresh limiter lets in at most
// burst requests at once, and that RetryAfter tells the truth over requests
// made gap apart: 0 means Allow succeeds right now, and after waiting what it
// says, Allow succeeds. newLimiter runs inside the bubble.
func fuzzLimiter(t *testing.T, newLimiter func() Limiter, burst int, requests uint8, gap int64) {
	synctest.Test(t, func(t *testing.T) {
		// No time passes here, so nothing can refill or expire.
		if got := allowN(newLimiter(), min(burst, 1000)+1); got > burst {
			t.Fatalf("allowed %d requests at once, want at most %d", got, burst)
		}

		// The fake clock crashes the runtime past ~260 years, so stop at 200.
		budget := 200 * 365 * 24 * time.Hour
		sleep := func(d time.Duration) bool {
			if d > budget {
				return false
			}
			time.Sleep(d)
			budget -= max(d, 0)
			return true
		}

		l := newLimiter()
		for i := range int(requests) {
			if !sleep(time.Duration(gap)) { // negative gap: no sleep
				return
			}

			wait := l.(RetryAfterer).RetryAfter()
			ok := l.Allow() // no time passes in between
			if wait < 0 {
				t.Fatalf("request %d: negative RetryAfter %s", i, wait)
			}
			if ok != (wait == 0) {
				t.Fatalf("request %d: Allow=%v but RetryAfter was %s", i, ok, wait)
			}
			if ok {
				continue
			}

			// Ask again: a rejection can change the wait (TokenBucket cooldown).
			wait = l.(RetryAfterer).RetryAfter()
			if wait <= 0 {
				t.Fatalf("request %d: rejected but RetryAfter is then %s", i, wait)
			}
			if !sleep(wait) {
				return
			}
			if !l.Allow() {
				t.Fatalf("request %d: still rejected after waiting RetryAfter %s", i, wait)
			}
		}
	})
}
