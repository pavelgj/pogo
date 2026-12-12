package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDevListenAddr(t *testing.T) {
	cases := map[string]string{
		":3000":          "127.0.0.1:3000",
		"127.0.0.1:3000": "127.0.0.1:3000",
		"0.0.0.0:3000":   "0.0.0.0:3000",
		"[::1]:3000":     "[::1]:3000",
	}
	for in, want := range cases {
		if got := devListenAddr(in); got != want {
			t.Errorf("devListenAddr(%q) = %q, want %q", in, got, want)
		}
	}
	for addr, want := range map[string]bool{
		"127.0.0.1:3000":     true,
		"localhost:3000":     true,
		"[::1]:3000":         true,
		"0.0.0.0:3000":       false,
		"192.168.1.5:3000":   false,
		"[::]:3000":          false,
		"devbox.lan:3000":    false,
		"app.localhost:3000": true,
	} {
		if got := isLoopbackAddr(addr); got != want {
			t.Errorf("isLoopbackAddr(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestDevHostGuard(t *testing.T) {
	h := devHostGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	for host, want := range map[string]int{
		"localhost:3000":     http.StatusNoContent,
		"LOCALHOST:3000":     http.StatusNoContent,
		"localhost.:3000":    http.StatusNoContent,
		"127.0.0.1:3000":     http.StatusNoContent,
		"127.0.0.2:3000":     http.StatusNoContent,
		"[::1]:3000":         http.StatusNoContent,
		"app.localhost:3000": http.StatusNoContent,
		"localhost":          http.StatusNoContent,
		"evil.example:3000":  http.StatusForbidden,
		"localhost.evil.com": http.StatusForbidden,
		"192.168.1.5:3000":   http.StatusForbidden,
		"127.0.0.1.nip.io":   http.StatusForbidden,
		"":                   http.StatusForbidden,
	} {
		req := httptest.NewRequest("GET", "/_pogo/events", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %q: status %d, want %d", host, rec.Code, want)
		}
	}
}

func TestFormatDevURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:3000":   "http://localhost:3000",
		"0.0.0.0:3000":     "http://localhost:3000",
		"192.168.1.5:8080": "http://192.168.1.5:8080",
		"[fe80::1]:3000":   "http://[fe80::1]:3000",
	}
	for in, want := range cases {
		if got := formatDevURL(in); got != want {
			t.Errorf("formatDevURL(%q) = %q, want %q", in, got, want)
		}
	}
}
