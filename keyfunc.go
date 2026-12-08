package traintracks

import (
	"net"
	"net/http"
)

// KeyFunc returns the key identifying who sent r, or false if there is none.
type KeyFunc func(r *http.Request) (string, bool)

// ByIP keys requests by the callers IP address.
func ByIP(r *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "", false
	}
	return host, true
}

// ByHeader keys requests by the value of the named header.
func ByHeader(name string) KeyFunc {
	return func(r *http.Request) (string, bool) {
		v := r.Header.Get(name)
		if v == "" {
			return "", false
		}
		return v, true
	}
}
