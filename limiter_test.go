package traintracks

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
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
