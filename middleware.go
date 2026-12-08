package traintracks

import "net/http"

// Middleware limits each client, identified by key, using pc.
// Requests over the limit get 429 Too Many Requests.
func Middleware(pc *PerClient, key KeyFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k, ok := key(r)
			if !ok {
				http.Error(w, "missing client key", http.StatusBadRequest)
				return
			}

			if !pc.Allow(k) {
				http.Error(w, "too many requests", http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
