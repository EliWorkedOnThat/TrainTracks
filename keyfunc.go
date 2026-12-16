package traintracks

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/netip"
)

// KeyFunc returns the key identifying who sent r, or false if there is none.
type KeyFunc func(r *http.Request) (string, bool)

// ByIP keys requests by the caller's IP address. RemoteAddr may be
// "ip:port", as Go's server sets it, or a bare IP, as some proxy
// middleware sets it. Anything that isn't an IP gives no key.
// IPv6 callers are keyed by their /64, the block one customer gets.
func ByIP(r *http.Request) (string, bool) {
	ip, err := netip.ParseAddr(r.RemoteAddr)
	if err != nil {
		ap, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return "", false
		}
		ip = ap.Addr()
	}

	// "1.2.3.4" for "::ffff:1.2.3.4", so IPv4 isn't mistaken for IPv6 below.
	ip = ip.Unmap()
	if ip.Is6() {
		p, err := ip.Prefix(64)
		if err != nil {
			return "", false // can't happen: 64 bits always fits in IPv6
		}
		return p.String(), true // e.g. "2001:db8:1:2::/64"
	}
	return ip.String(), true
}

// ByHeader keys requests by the value of the named header. The value is
// hashed (SHA-256, first 10 bytes, hex), so every key is 20 characters
// however long the header is.
func ByHeader(name string) KeyFunc {
	return func(r *http.Request) (string, bool) {
		v := r.Header.Get(name)
		if v == "" {
			return "", false
		}
		sum := sha256.Sum256([]byte(v))
		return hex.EncodeToString(sum[:10]), true
	}
}
