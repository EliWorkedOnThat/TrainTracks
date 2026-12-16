package traintracks

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestByIP(t *testing.T) {
	tests := []struct {
		remoteAddr string
		wantKey    string
		wantOK     bool
	}{
		{"203.0.113.7:5678", "203.0.113.7", true},
		{"[::1]:8080", "::/64", true},
		{"203.0.113.7", "203.0.113.7", true}, // bare IP, as proxy middleware sets it
		{"::1", "::/64", true},
		{"[2001:db8:1:2::1]:80", "2001:db8:1:2::/64", true},
		{"[2001:db8:1:2:a:b:c:d]:80", "2001:db8:1:2::/64", true}, // same /64, same key
		{"[2001:db8:1:3::1]:80", "2001:db8:1:3::/64", true},      // next /64, own key
		{"[fe80::1%eth0]:80", "fe80::/64", true},                 // zone dropped
		{"[0:0:0:0:0:0:0:1]:80", "::/64", true},                  // one spelling per address
		{"[::ffff:1.2.3.4]:80", "1.2.3.4", true},                 // IPv4 written as IPv6
		{"", "", false},
		{":80", "", false}, // no IP
		{"evil.com:80", "", false},
		{"localhost:80", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.remoteAddr, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.remoteAddr

			key, ok := ByIP(r)
			if key != tt.wantKey || ok != tt.wantOK {
				t.Errorf("got (%q, %v), want (%q, %v)", key, ok, tt.wantKey, tt.wantOK)
			}
		})
	}
}

func TestByHeader(t *testing.T) {
	keyFunc := ByHeader("X-API-Key")

	t.Run("present", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-API-Key", "abc123")

		const want = "6ca13d52ca70c883e0f0" // SHA-256("abc123")[:10]
		if key, ok := keyFunc(r); key != want || !ok {
			t.Errorf("got (%q, %v), want (%q, true)", key, ok, want)
		}
	})

	t.Run("missing", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/", nil)

		if _, ok := keyFunc(r); ok {
			t.Error("found a key in a request without the header")
		}
	})

	t.Run("empty", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-API-Key", "")

		if _, ok := keyFunc(r); ok {
			t.Error("accepted an empty header as a key")
		}
	})
}

// Fuzzing

func FuzzByIP(f *testing.F) {
	f.Add("203.0.113.7:5678")
	f.Add("[::1]:8080")
	f.Add("203.0.113.7")
	f.Add("[2001:db8:1:2:a:b:c:d]:80")

	f.Fuzz(func(t *testing.T, remoteAddr string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remoteAddr

		key, ok := ByIP(r)
		if !ok {
			return
		}

		// A key must be an IPv4 address or an IPv6 /64, in its one standard
		// spelling, so one caller can't get many keys or share one with others.
		if ip, err := netip.ParseAddr(key); err == nil {
			if !ip.Is4() || ip.String() != key {
				t.Fatalf("RemoteAddr %q: key %q, want an IPv4 address in standard form", remoteAddr, key)
			}
			return
		}
		p, err := netip.ParsePrefix(key)
		if err != nil {
			t.Fatalf("RemoteAddr %q: key %q is neither an IP nor a prefix", remoteAddr, key)
		}
		if !p.Addr().Is6() || p.Bits() != 64 || p.Masked().String() != key {
			t.Fatalf("RemoteAddr %q: key %q, want an IPv6 /64 in standard form", remoteAddr, key)
		}
	})
}

func FuzzByHeader(f *testing.F) {
	f.Add("X-API-Key", "abc123")
	f.Add("X-API-Key", "")

	f.Fuzz(func(t *testing.T, name, value string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set(name, value)

		// An empty value is no key; any other gives a 20-char key, the same every time.
		key, ok := ByHeader(name)(r)
		if ok != (value != "") {
			t.Fatalf("header %q=%q: got ok=%v", name, value, ok)
		}
		if ok && len(key) != 20 {
			t.Fatalf("header %q=%q: key %q is %d chars, want 20", name, value, key, len(key))
		}
		if again, _ := ByHeader(name)(r); again != key {
			t.Fatalf("header %q=%q: got %q then %q", name, value, key, again)
		}
	})
}
