package traintracks

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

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

	return Middleware(pc, key)(handler), &reached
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
