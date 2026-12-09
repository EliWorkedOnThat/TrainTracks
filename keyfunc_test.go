package traintracks

import (
	"net/http/httptest"
	"testing"
)

func TestByIP(t *testing.T) {
	tests := []struct {
		remoteAddr string
		wantKey    string
		wantOK     bool
	}{
		{"203.0.113.7:5678", "203.0.113.7", true},
		{"[::1]:8080", "::1", true},
		{"203.0.113.7", "", false}, // no port
		{"", "", false},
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

		if key, ok := keyFunc(r); key != "abc123" || !ok {
			t.Errorf("got (%q, %v), want (\"abc123\", true)", key, ok)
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
