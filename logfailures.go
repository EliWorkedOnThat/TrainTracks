package traintracks

import (
	"context"
	"log/slog"
	"sync/atomic"
)

// LogFailures wraps l so its failures are logged once per outage, not once per
// request: one line when Decide starts failing, one when it works again.
// A nil logger means slog.Default(). Errors still reach the caller unchanged.
func LogFailures(l KeyedLimiter, logger *slog.Logger) KeyedLimiter {
	if l == nil {
		return nil // so Middleware still reports ErrNilLimiter
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &failureLogger{limiter: l, logger: logger}
}

// failureLogger is the KeyedLimiter returned by LogFailures.
type failureLogger struct {
	limiter KeyedLimiter
	logger  *slog.Logger
	failing atomic.Bool // true from the first failure until the next success
}

func (fl *failureLogger) Decide(ctx context.Context, key string) (Decision, error) {
	d, err := fl.limiter.Decide(ctx, key)

	switch {
	case err == nil:
		if fl.failing.CompareAndSwap(true, false) {
			fl.logger.Info("traintracks: limiter recovered")
		}
	case ctx.Err() != nil:
		// The request was canceled or timed out: not a limiter outage.
	default:
		if fl.failing.CompareAndSwap(false, true) {
			fl.logger.Error("traintracks: limiter failing", "err", err)
		}
	}

	return d, err
}
