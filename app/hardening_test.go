//go:build !(js && wasm)

package app_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

func TestTrailingSlashRedirectsToCanonicalPath(t *testing.T) {
	srv := newSecurityServer(app.ServerConfig{})
	srv.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/vault" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	h := srv.Handler()

	resp, body := serve(h, httptest.NewRequest(http.MethodGet, "/vault/?x=1", nil))
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != "/vault?x=1" || strings.Contains(body, "gold") {
		t.Errorf("GET /vault/: %d Location=%q body=%q, want 308 to /vault?x=1", resp.StatusCode, resp.Header.Get("Location"), body)
	}

	for target, want := range map[string]string{
		"/vault///":     "/vault",
		"/files/a/?q=1": "/files/a?q=1",
	} {
		_, body := serve(h, httptest.NewRequest(http.MethodGet, dataURL(target), nil))
		var pd app.PageData
		if err := json.Unmarshal([]byte(body), &pd); err != nil {
			t.Fatalf("data %s: %v (%s)", target, err, body)
		}
		if pd.Redirect != want || strings.Contains(body, "gold") {
			t.Errorf("data %s: redirect=%q body=%q, want %q", target, pd.Redirect, body, want)
		}
	}

	// The root path stays as is.
	if resp, _ := serve(h, httptest.NewRequest(http.MethodGet, "/", nil)); resp.StatusCode != http.StatusOK {
		t.Errorf("GET /: %d", resp.StatusCode)
	}
}

func TestMatchPatternDecodesLikeServer(t *testing.T) {
	if _, ok := app.MatchPattern("/admin", "/%61dmin"); !ok {
		t.Error("/%61dmin should match /admin")
	}
	params, ok := app.MatchPattern("/files/:name", "/files/a%2Fb")
	if !ok || params["name"] != "a/b" {
		t.Errorf("params=%v ok=%v, want name=a/b", params, ok)
	}
	// A malformed escape is left alone rather than failing the match.
	params, ok = app.MatchPattern("/files/:name", "/files/100%")
	if !ok || params["name"] != "100%" {
		t.Errorf("params=%v ok=%v, want name=100%%", params, ok)
	}
}

func TestDataPathAllowsBackslashInQuery(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{}).Handler()
	resp, body := serve(h, httptest.NewRequest(http.MethodGet, dataURL(`/files/a?q=C:\Users`), nil))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("backslash in query: %d %s", resp.StatusCode, body)
	}
	resp, _ = serve(h, httptest.NewRequest(http.MethodGet, dataURL(`/files\a`), nil))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("backslash in path: %d, want 400", resp.StatusCode)
	}
}

var (
	panicLoadR = app.DefineRoute("/panic-load", "P", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.Empty() })
	panicViewR = app.DefineRoute("/panic-view", "P", func(c *ui.Ctx, _ struct{}) ui.Node { panic("view exploded: hunter2") })
	panicRPC   = rpc.Define[struct{}, struct{}]("POST", "/api/panic")
)

func TestPanicsBecome500(t *testing.T) {
	for _, dev := range []bool{false, true} {
		srv := newSecurityServer(app.ServerConfig{DevMode: dev})
		srv.HandleRoute(panicLoadR, func(context.Context, *http.Request) (struct{}, error) { panic("loader exploded: hunter2") })
		srv.HandleRoute(panicViewR, nil)
		srv.HandleRPC(panicRPC, func(context.Context, struct{}) (struct{}, error) { panic("rpc exploded: hunter2") })
		h := srv.Handler()
		for name, req := range map[string]*http.Request{
			"loader": httptest.NewRequest(http.MethodGet, "/panic-load", nil),
			"data":   httptest.NewRequest(http.MethodGet, dataURL("/panic-load"), nil),
			"view":   httptest.NewRequest(http.MethodGet, "/panic-view", nil),
			"rpc":    postJSON("/api/panic", "application/json", `{}`),
		} {
			resp, body := serve(h, req)
			if resp.StatusCode != http.StatusInternalServerError || strings.Contains(body, "hunter2") != dev {
				t.Errorf("dev=%v %s: %d body=%q", dev, name, resp.StatusCode, body)
			}
			// Navigation fetches and RPCs answer in the JSON their clients decode.
			var decoded struct {
				Status int    `json:"status"`
				Error  string `json:"error"`
			}
			switch name {
			case "data", "rpc":
				if err := json.Unmarshal([]byte(body), &decoded); err != nil || decoded.Error == "" || resp.Header.Get("Content-Type") != "application/json" {
					t.Errorf("dev=%v %s: want a JSON error, got %q (%s)", dev, name, body, resp.Header.Get("Content-Type"))
				}
				if name == "data" && decoded.Status != http.StatusInternalServerError {
					t.Errorf("dev=%v data: PageData.Status=%d", dev, decoded.Status)
				}
			}
		}
	}
}

func TestDefaultSecurityHeaders(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{}).Handler()
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/", nil),
		httptest.NewRequest(http.MethodGet, dataURL("/"), nil),
		httptest.NewRequest(http.MethodGet, "/missing", nil),
		postJSON("/api/echo", "application/json", `{"msg":"hi"}`),
	} {
		resp, _ := serve(h, req)
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options=%q", req.Method, req.URL, got)
		}
	}
	resp, _ := serve(h, postJSON("/api/echo", "application/json", `{"msg":"hi"}`))
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("RPC Cache-Control=%q, want no-store", got)
	}
}

var (
	cachedR   = app.DefineRoute("/cached", "C", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.Empty() })
	cachedRPC = rpc.Define[struct{}, struct{}]("GET", "/api/cached")
)

func TestHandlersCanOptIntoCaching(t *testing.T) {
	srv := newSecurityServer(app.ServerConfig{})
	srv.HandleRoute(cachedR, func(ctx context.Context, _ *http.Request) (struct{}, error) {
		app.SetHeader(ctx, "Cache-Control", "public, max-age=60")
		return struct{}{}, nil
	})
	srv.HandleRPC(cachedRPC, func(ctx context.Context, _ struct{}) (struct{}, error) {
		app.SetHeader(ctx, "Cache-Control", "public, max-age=60")
		return struct{}{}, nil
	})
	h := srv.Handler()
	for _, path := range []string{"/cached", "/api/cached"} {
		resp, _ := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if got := resp.Header.Get("Cache-Control"); got != "public, max-age=60" {
			t.Errorf("%s Cache-Control=%q", path, got)
		}
	}
}

func TestRPCMethodRequired(t *testing.T) {
	for _, method := range []string{"", "get", "OPTIONS", "CONNECT"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("rpc.Define(%q) did not panic", method)
				}
			}()
			rpc.Define[struct{}, struct{}](method, "/api/x")
		}()
	}
	defer func() {
		if recover() == nil {
			t.Error("HandleRPC with a method-less Endpoint literal did not panic")
		}
	}()
	app.NewServer(app.ServerConfig{}).HandleRPC(rpc.Endpoint[struct{}, struct{}]{Path: "/api/x"}, func(context.Context, struct{}) (struct{}, error) {
		return struct{}{}, nil
	})
}

func TestDevModeHostGuard(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{DevMode: true}).Handler()
	req := func(local net.IP, host string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Host = host
		return r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: local, Port: 3000}))
	}
	loopback, lan := net.IPv4(127, 0, 0, 1), net.IPv4(192, 168, 1, 5)
	for _, c := range []struct {
		local net.IP
		host  string
		want  int
	}{
		{loopback, "evil.example:3000", http.StatusForbidden},
		{loopback, "localhost:3000", http.StatusOK},
		{loopback, "app.localhost:3000", http.StatusOK},
		{loopback, "127.0.0.1:3000", http.StatusOK},
		{loopback, "[::1]:3000", http.StatusOK},
		{lan, "devbox.lan:3000", http.StatusOK},
	} {
		if resp, _ := serve(h, req(c.local, c.host)); resp.StatusCode != c.want {
			t.Errorf("local=%s Host=%s: %d, want %d", c.local, c.host, resp.StatusCode, c.want)
		}
	}
	// Outside DevMode the app is expected to sit behind a real hostname.
	prod := newSecurityServer(app.ServerConfig{}).Handler()
	if resp, _ := serve(prod, req(loopback, "evil.example")); resp.StatusCode != http.StatusOK {
		t.Errorf("prod: %d, want 200", resp.StatusCode)
	}
}

func TestPublicSymlinksStayInside(t *testing.T) {
	dir := t.TempDir()
	pub := filepath.Join(dir, "public")
	secret := filepath.Join(dir, "secret")
	for _, d := range []string{pub, secret} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(pub, "ok.txt"), []byte("ok"), 0o644))
	must(os.WriteFile(filepath.Join(secret, "key.txt"), []byte("hunter2"), 0o644))
	must(os.Symlink(filepath.Join(secret, "key.txt"), filepath.Join(pub, "key.txt")))
	must(os.Symlink(secret, filepath.Join(pub, "dir")))
	must(os.Symlink("ok.txt", filepath.Join(pub, "alias.txt")))
	must(os.WriteFile(filepath.Join(pub, ".env"), []byte("hunter2"), 0o644))
	must(os.Symlink(".env", filepath.Join(pub, "env.txt")))
	must(os.MkdirAll(filepath.Join(pub, "real"), 0o755))
	must(os.WriteFile(filepath.Join(pub, "real", "x.txt"), []byte("x"), 0o644))
	must(os.Symlink("real", filepath.Join(pub, "linked")))

	h := newSecurityServer(app.ServerConfig{PublicDir: pub}).Handler()
	for path, want := range map[string]int{
		"/public/ok.txt":       http.StatusOK,
		"/public/real/x.txt":   http.StatusOK,
		"/public/key.txt":      http.StatusNotFound,
		"/public/dir/key.txt":  http.StatusNotFound,
		"/public/env.txt":      http.StatusNotFound, // in-directory link to a dotfile
		"/public/alias.txt":    http.StatusNotFound, // pogo build drops links, so dev does too
		"/public/linked/x.txt": http.StatusNotFound, // a linked directory along the way
	} {
		resp, body := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if resp.StatusCode != want || strings.Contains(body, "hunter2") {
			t.Errorf("GET %s: %d %q, want %d", path, resp.StatusCode, body, want)
		}
	}
}
