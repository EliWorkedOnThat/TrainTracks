package traintracks

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Errors returned by Middleware for an invalid MiddlewareConfig. Check with errors.Is.
var (
	ErrNilLimiter = errors.New("traintracks: Limiter must not be nil")
	ErrNilKey     = errors.New("traintracks: Key must not be nil")
)

// MiddlewareConfig configures Middleware.
type MiddlewareConfig struct {
	Limiter KeyedLimiter // required: a *PerClient or a ttredis limiter
	Key     KeyFunc      // required

	// Optional. Leave nil to keep the default plain-text responses.
	OnLimited    func(w http.ResponseWriter, r *http.Request, wait time.Duration)
	OnMissingKey func(w http.ResponseWriter, r *http.Request)

	// Optional. Called when Limiter fails (e.g. Redis is down). Return true to
	// let the request through; return false after writing a response yourself.
	// Leave nil to let every such request through.
	OnError func(w http.ResponseWriter, r *http.Request, err error) (allow bool)
}

// Middleware limits each client, identified by config.Key, using
// config.Limiter, or returns an error if config is invalid.
//
// Requests without a key go to OnMissingKey (default: 400 Bad Request).
// Requests over the limit go to OnLimited (default: 429 Too Many Requests),
// with a Retry-After header already set when the wait is known.
// Custom handlers must write the status code themselves.
func Middleware(config MiddlewareConfig) (func(http.Handler) http.Handler, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}

	// config is a copy, so filling in defaults doesn't touch the caller's.
	if config.OnMissingKey == nil {
		config.OnMissingKey = func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "missing client key", http.StatusBadRequest)
		}
	}
	if config.OnLimited == nil {
		config.OnLimited = func(w http.ResponseWriter, r *http.Request, wait time.Duration) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
		}
	}
	if config.OnError == nil {
		config.OnError = func(w http.ResponseWriter, r *http.Request, err error) bool {
			return true // fail open
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k, ok := config.Key(r)
			if !ok {
				config.OnMissingKey(w, r)
				return
			}

			d, err := config.Limiter.Decide(r.Context(), k)
			if err != nil {
				if config.OnError(w, r, err) {
					next.ServeHTTP(w, r)
				}
				return
			}

			if !d.Allowed {
				if d.RetryAfter > 0 {
					seconds := int(math.Ceil(d.RetryAfter.Seconds())) // whole seconds, rounded up
					w.Header().Set("Retry-After", strconv.Itoa(seconds))
				}
				config.OnLimited(w, r, d.RetryAfter)
				return
			}

			next.ServeHTTP(w, r)
		})
	}, nil
}

// validate returns all problems with c joined into one error, or nil.
func (c MiddlewareConfig) validate() error {
	var errs []error

	if c.Limiter == nil {
		errs = append(errs, ErrNilLimiter)
	}

	if c.Key == nil {
		errs = append(errs, ErrNilKey)
	}

	return errors.Join(errs...)
}
