package traintracks

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// switchLimiter fails while err is set, and allows everything otherwise.
type switchLimiter struct{ err error }

func (s *switchLimiter) Decide(context.Context, string) (Decision, error) {
	if s.err != nil {
		return Decision{}, s.err
	}
	return Decision{Allowed: true}, nil
}

// newLogged wraps l with LogFailures and returns the buffer it logs to.
func newLogged(l KeyedLimiter) (KeyedLimiter, *bytes.Buffer) {
	var buf bytes.Buffer
	return LogFailures(l, slog.New(slog.NewTextHandler(&buf, nil))), &buf
}

// checkLogged fails t unless buf holds exactly failing and recovered lines of each kind.
func checkLogged(t *testing.T, buf *bytes.Buffer, failing, recovered int) {
	t.Helper()
	if got := strings.Count(buf.String(), "limiter failing"); got != failing {
		t.Errorf("%d \"failing\" lines, want %d", got, failing)
	}
	if got := strings.Count(buf.String(), "limiter recovered"); got != recovered {
		t.Errorf("%d \"recovered\" lines, want %d", got, recovered)
	}
}

// Config

// A nil limiter stays nil, so Middleware still reports ErrNilLimiter.
func TestLogFailuresNil(t *testing.T) {
	if l := LogFailures(nil, nil); l != nil {
		t.Errorf("got %v, want nil", l)
	}
	_, err := Middleware(MiddlewareConfig{Limiter: LogFailures(nil, nil), Key: ByIP})
	if !errors.Is(err, ErrNilLimiter) {
		t.Errorf("got %v, want ErrNilLimiter", err)
	}
}

// Behavior

func TestLogFailuresOncePerOutage(t *testing.T) {
	down := errors.New("redis down")
	inner := &switchLimiter{}
	l, buf := newLogged(inner)
	ctx := t.Context()

	l.Decide(ctx, "alice")
	checkLogged(t, buf, 0, 0) // working: nothing to say

	inner.err = down
	for range 5 {
		if _, err := l.Decide(ctx, "alice"); !errors.Is(err, down) {
			t.Fatalf("got %v, want the limiter's error", err)
		}
	}
	checkLogged(t, buf, 1, 0)

	inner.err = nil
	l.Decide(ctx, "alice")
	l.Decide(ctx, "alice")
	checkLogged(t, buf, 1, 1)

	inner.err = down // a second outage is logged too
	l.Decide(ctx, "alice")
	checkLogged(t, buf, 2, 1)
}

// A canceled request is the client's doing, not an outage.
func TestLogFailuresIgnoresCanceled(t *testing.T) {
	l, buf := newLogged(&switchLimiter{err: context.Canceled})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	l.Decide(ctx, "alice")
	checkLogged(t, buf, 0, 0)
}

// Concurrency

// Many requests failing at once still log one line.
func TestLogFailuresConcurrent(t *testing.T) {
	l, buf := newLogged(&switchLimiter{err: errors.New("redis down")})

	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() { l.Decide(t.Context(), "alice") })
	}
	wg.Wait()

	checkLogged(t, buf, 1, 0)
}
