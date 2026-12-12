package traintracks

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// Config

func TestMiddlewareConfig(t *testing.T) {
	pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter { return nil }}))

	if _, err := Middleware(MiddlewareConfig{Limiter: pc, Key: ByIP}); err != nil {
		t.Errorf("valid config: got %v", err)
	}

	_, err := Middleware(MiddlewareConfig{})
	if !errors.Is(err, ErrNilLimiter) || !errors.Is(err, ErrNilKey) {
		t.Errorf("empty config: got %v, want both ErrNilLimiter and ErrNilKey", err)
	}
}

// Behavior

// newTestServer limits each client to 2 requests per hour and counts the
// requests that reach the handler.
func newTestServer(key KeyFunc) (http.Handler, *int) {
	pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter {
		return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: 2}))
	}}))

	reached := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
	})

	mw := must(Middleware(MiddlewareConfig{Limiter: pc, Key: key}))
	return mw(handler), &reached
}

// send makes one request from remoteAddr and returns the status code.
func send(h http.Handler, remoteAddr string, header http.Header) int {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remoteAddr
	if header != nil {
		r.Header = header
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestMiddlewareLimits(t *testing.T) {
	h, reached := newTestServer(ByIP)
	want := []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}

	for i, code := range want {
		if got := send(h, "203.0.113.7:1234", nil); got != code {
			t.Errorf("request %d: got %d, want %d", i+1, got, code)
		}
	}
	if *reached != 2 {
		t.Errorf("handler reached %d times, want 2", *reached)
	}
}

func TestMiddlewareSeparatesClients(t *testing.T) {
	h, _ := newTestServer(ByIP)
	send(h, "203.0.113.7:1234", nil)
	send(h, "203.0.113.7:1234", nil)

	if got := send(h, "198.51.100.9:1234", nil); got != http.StatusOK {
		t.Errorf("second client got %d, want 200", got)
	}
}

// Requests without a key fail closed, so a missing header can't skip the limit.
func TestMiddlewareMissingKey(t *testing.T) {
	h, reached := newTestServer(ByHeader("X-API-Key"))

	if got := send(h, "203.0.113.7:1234", nil); got != http.StatusBadRequest {
		t.Errorf("got %d, want 400", got)
	}
	if *reached != 0 {
		t.Error("handler reached without a key")
	}

	header := http.Header{"X-Api-Key": {"abc123"}}
	if got := send(h, "203.0.113.7:1234", header); got != http.StatusOK {
		t.Errorf("with key: got %d, want 200", got)
	}
}

func TestMiddlewareRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := newTestServer(ByIP)

		get := func() *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "203.0.113.7:1234"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}

		if got := get().Header().Get("Retry-After"); got != "" {
			t.Errorf("allowed request has Retry-After %q", got)
		}
		get()

		time.Sleep(90 * time.Second)
		w := get()
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("got %d, want 429", w.Code)
		}
		if got := w.Header().Get("Retry-After"); got != "3510" { // 1h - 90s
			t.Errorf("Retry-After = %q, want 3510", got)
		}
	})
}

// A wait under a second rounds up to 1, never down to 0.
func TestMiddlewareRetryAfterRoundsUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter {
			return must(NewTokenBucket(TokenBucketConfig{Capacity: 1, RefillRate: 4, InitialTokenCount: 1}))
		}}))
		mw := must(Middleware(MiddlewareConfig{Limiter: pc, Key: ByIP}))
		h := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

		var w *httptest.ResponseRecorder
		for range 2 {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "203.0.113.7:1234"
			w = httptest.NewRecorder()
			h.ServeHTTP(w, r)
		}

		if got := w.Header().Get("Retry-After"); got != "1" { // 0.25s
			t.Errorf("Retry-After = %q, want 1", got)
		}
	})
}

// Custom responses

func TestMiddlewareCustomResponses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter {
			return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Minute, Capacity: 1}))
		}}))
		mw := must(Middleware(MiddlewareConfig{
			Limiter: pc,
			Key:     ByHeader("X-API-Key"),
			OnLimited: func(w http.ResponseWriter, r *http.Request, wait time.Duration) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprintf(w, `{"retry_in":%d}`, int(wait.Seconds()))
			},
			OnMissingKey: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, "api key required")
			},
		}))
		h := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

		get := func(header http.Header) *httptest.ResponseRecorder {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header = header
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}

		w := get(nil)
		if w.Code != http.StatusUnauthorized || w.Body.String() != "api key required" {
			t.Errorf("missing key: got %d %q, want 401 \"api key required\"", w.Code, w.Body.String())
		}

		key := http.Header{"X-Api-Key": {"abc123"}}
		get(key)
		w = get(key)
		if w.Code != http.StatusTooManyRequests {
			t.Fatalf("limited: got %d, want 429", w.Code)
		}
		if got := w.Body.String(); got != `{"retry_in":60}` {
			t.Errorf("limited body = %q, want {\"retry_in\":60}", got)
		}
		if got := w.Header().Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := w.Header().Get("Retry-After"); got != "60" { // still set for custom handlers
			t.Errorf("Retry-After = %q, want 60", got)
		}
	})
}

// Errors

// brokenLimiter fails every Decide, like a limiter whose Redis is down.
type brokenLimiter struct{ err error }

func (b brokenLimiter) Decide(context.Context, string) (Decision, error) {
	return Decision{}, b.err
}

// newBrokenServer returns a handler whose limiter always fails, and counts
// the requests that reach it.
func newBrokenServer(onError func(http.ResponseWriter, *http.Request, error) bool) (http.Handler, *int) {
	reached := 0
	mw := must(Middleware(MiddlewareConfig{
		Limiter: brokenLimiter{errors.New("redis down")},
		Key:     ByIP,
		OnError: onError,
	}))
	return mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ })), &reached
}

// By default a failing limiter lets requests through, so an outage doesn't take the app down.
func TestMiddlewareErrorFailsOpen(t *testing.T) {
	h, reached := newBrokenServer(nil)

	if got := send(h, "203.0.113.7:1234", nil); got != http.StatusOK {
		t.Errorf("got %d, want 200", got)
	}
	if *reached != 1 {
		t.Errorf("handler reached %d times, want 1", *reached)
	}
}

func TestMiddlewareOnError(t *testing.T) {
	var got error
	h, reached := newBrokenServer(func(w http.ResponseWriter, r *http.Request, err error) bool {
		got = err
		http.Error(w, "try later", http.StatusServiceUnavailable)
		return false
	})

	if code := send(h, "203.0.113.7:1234", nil); code != http.StatusServiceUnavailable {
		t.Errorf("got %d, want 503", code)
	}
	if *reached != 0 {
		t.Error("handler reached after OnError returned false")
	}
	if got == nil || got.Error() != "redis down" {
		t.Errorf("OnError got %v, want the limiter's error", got)
	}
}

// Benchmarks

// discardWriter is a ResponseWriter that throws the body away. Unlike
// httptest.ResponseRecorder, its memory doesn't grow over millions of requests.
type discardWriter struct{ header http.Header }

func (w *discardWriter) Header() http.Header         { return w.header }
func (w *discardWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w *discardWriter) WriteHeader(int)             {}

// benchServer limits each client to capacity requests per hour, in front
// of a handler that does nothing.
func benchServer(capacity int) http.Handler {
	pc := must(NewPerClient(PerClientConfig{NewLimiter: func() Limiter {
		return must(NewFixedWindow(FixedWindowConfig{Timeframe: time.Hour, Capacity: capacity}))
	}}))
	mw := must(Middleware(MiddlewareConfig{Limiter: pc, Key: ByIP}))
	return mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
}

func BenchmarkMiddleware(b *testing.B) {
	const addr = "203.0.113.7:1234"

	// One client that never runs out: the cost added to every passing request.
	b.Run("allow", func(b *testing.B) {
		h := benchServer(math.MaxInt)
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		w := &discardWriter{header: http.Header{}}
		for b.Loop() {
			h.ServeHTTP(w, r)
		}
		if code := send(h, addr, nil); code != http.StatusOK {
			b.Fatalf("got %d after the benchmark, want 200", code)
		}
	})

	// One client already over the limit: 429 with Retry-After every time.
	b.Run("reject", func(b *testing.B) {
		h := benchServer(1)
		if code := send(h, addr, nil); code != http.StatusOK {
			b.Fatalf("first request got %d, want 200", code)
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		w := &discardWriter{header: http.Header{}}
		for b.Loop() {
			h.ServeHTTP(w, r)
		}
		if code := send(h, addr, nil); code != http.StatusTooManyRequests {
			b.Fatalf("got %d after the benchmark, want 429", code)
		}
	})
}
