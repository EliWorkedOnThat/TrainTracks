package traintracks

import (
	"math"
	"net/http"
	"strconv"
)

// Middleware limits each client, identified by key, using pc.
// Requests over the limit get 429 Too Many Requests, with a Retry-After
// header when the client's Limiter implements RetryAfterer.
func Middleware(pc *PerClient, key KeyFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k, ok := key(r)
			if !ok {
				http.Error(w, "missing client key", http.StatusBadRequest)
				return
			}

			if !pc.Allow(k) {
				// Headers must be set before http.Error writes the status.
				if wait := pc.RetryAfter(k); wait > 0 {
					seconds := int(math.Ceil(wait.Seconds())) // whole seconds, rounded up
					w.Header().Set("Retry-After", strconv.Itoa(seconds))
				}
				http.Error(w, "too many requests", http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
