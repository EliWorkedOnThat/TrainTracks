package ttredis

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// A Redis limiter plugs into the middleware, and a Redis outage fails open.
func TestMiddleware(t *testing.T) {
	r := newFakeRedis(t)
	fw := must(NewFixedWindow(r.client, "api", traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 1}))
	mw := must(traintracks.Middleware(traintracks.MiddlewareConfig{Limiter: fw, Key: traintracks.ByIP}))
	h := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	get := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = "203.0.113.7:1234"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	if w := get(); w.Code != http.StatusOK {
		t.Fatalf("first: got %d, want 200", w.Code)
	}
	w := get()
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "60" {
		t.Errorf("second: got %d, Retry-After %q, want 429 and 60", w.Code, w.Header().Get("Retry-After"))
	}

	r.Close() // Redis goes down
	if w := get(); w.Code != http.StatusOK {
		t.Errorf("Redis down: got %d, want 200 (fail open)", w.Code)
	}
}
