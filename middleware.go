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
	ErrNilPerClient = errors.New("traintracks: PerClient must not be nil")
	ErrNilKey       = errors.New("traintracks: Key must not be nil")
)

// MiddlewareConfig configures Middleware.
type MiddlewareConfig struct {
	PerClient *PerClient // required
	Key       KeyFunc    // required

	// Optional. Leave nil to keep the default plain-text responses.
	OnLimited    func(w http.ResponseWriter, r *http.Request, wait time.Duration)
	OnMissingKey func(w http.ResponseWriter, r *http.Request)
}

// Middleware limits each client, identified by config.Key, using
// config.PerClient, or returns an error if config is invalid.
//
// Requests without a key go to OnMissingKey (default: 400 Bad Request).
// Requests over the limit go to OnLimited (default: 429 Too Many Requests),
// with a Retry-After header already set when the client's Limiter implements
// RetryAfterer. Custom handlers must write the status code themselves.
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

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k, ok := config.Key(r)
			if !ok {
				config.OnMissingKey(w, r)
				return
			}

			if !config.PerClient.Allow(k) {
				wait := config.PerClient.RetryAfter(k)
				if wait > 0 {
					seconds := int(math.Ceil(wait.Seconds())) // whole seconds, rounded up
					w.Header().Set("Retry-After", strconv.Itoa(seconds))
				}
				config.OnLimited(w, r, wait)
				return
			}

			next.ServeHTTP(w, r)
		})
	}, nil
}

// validate returns all problems with c joined into one error, or nil.
func (c MiddlewareConfig) validate() error {
	var errs []error

	if c.PerClient == nil {
		errs = append(errs, ErrNilPerClient)
	}

	if c.Key == nil {
		errs = append(errs, ErrNilKey)
	}

	return errors.Join(errs...)
}
