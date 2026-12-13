//go:build !(js && wasm)

package rpc

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type searchReq struct {
	Path  string `json:"path"`
	Limit int    `json:"limit"`
}

type searchResp struct {
	Echo searchReq `json:"echo"`
}

func TestGETCarriesRequestInQuery(t *testing.T) {
	ep := Define[searchReq, searchResp]("GET", "/api/search")
	empty := Define[struct{}, searchResp]("GET", "/api/empty")
	mux := http.NewServeMux()
	Handle(mux, ep, func(_ context.Context, req searchReq) (searchResp, error) {
		return searchResp{Echo: req}, nil
	})
	var emptyQuery string
	mux.HandleFunc("GET /api/empty", func(w http.ResponseWriter, r *http.Request) {
		emptyQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	DefaultBaseURL = ts.URL
	defer func() { DefaultBaseURL = "" }()

	want := searchReq{Path: "/tmp/a b&c=d", Limit: 3}
	got, err := ep.Call(context.Background(), want)
	if err != nil {
		t.Fatal(err)
	}
	if got.Echo != want {
		t.Fatalf("server saw %+v, want %+v", got.Echo, want)
	}

	if _, err := empty.Call(context.Background(), struct{}{}); err != nil {
		t.Fatal(err)
	}
	if emptyQuery != "" {
		t.Errorf("empty request sent query %q, want none", emptyQuery)
	}

	// Malformed q is a 400, like a malformed body.
	resp, err := http.Get(ts.URL + "/api/search?q=%7Bnope")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad q: status %d, want 400", resp.StatusCode)
	}
}

// GET requests are cached by URL, so the body must never reach the handler, and
// ?q= counts against MaxBodyBytes like a body would.
func TestGETIgnoresBodyAndCapsQuery(t *testing.T) {
	ep := Define[searchReq, searchResp]("GET", "/api/search")
	mux := http.NewServeMux()
	HandleWithOptions(mux, ep, func(_ context.Context, req searchReq) (searchResp, error) {
		return searchResp{Echo: req}, nil
	}, HandlerOptions{MaxBodyBytes: 64})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	status := func(target, body string) int {
		t.Helper()
		var rdr io.Reader = http.NoBody
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, _ := http.NewRequest(http.MethodGet, ts.URL+target, rdr)
		req.Header.Set("Content-Type", "text/plain")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if got := status("/api/search", `{"path":"/poison"}`); got != http.StatusBadRequest {
		t.Errorf("fat GET: status %d, want 400", got)
	}
	if got := status("/api/search?q=%7B%7D", `{"path":"/poison"}`); got != http.StatusBadRequest {
		t.Errorf("fat GET with q: status %d, want 400", got)
	}
	long := `{"path":"` + strings.Repeat("a", 80) + `"}`
	if got := status("/api/search?q="+long, ""); got != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized q: status %d, want 413", got)
	}
	if got := status(`/api/search?q={"limit":1}`, ""); got != http.StatusOK {
		t.Errorf("small q: status %d, want 200", got)
	}
}

func TestRequestTarget(t *testing.T) {
	for _, tc := range []struct {
		method, path, payload, wantURL, wantBody string
	}{
		{"POST", "/api/x", `{"a":1}`, "/api/x", `{"a":1}`},
		{"GET", "/api/x", `{}`, "/api/x", ""},
		{"GET", "/api/x", `null`, "/api/x", ""},
		{"GET", "/api/x", `{"a":"b c"}`, "/api/x?q=%7B%22a%22%3A%22b+c%22%7D", ""},
		{"GET", "/api/x?v=1", `{"a":1}`, "/api/x?v=1&q=%7B%22a%22%3A1%7D", ""},
	} {
		u, b := requestTarget(tc.method, tc.path, []byte(tc.payload))
		if u != tc.wantURL || string(b) != tc.wantBody {
			t.Errorf("requestTarget(%s %s %s) = %q, %q; want %q, %q", tc.method, tc.path, tc.payload, u, b, tc.wantURL, tc.wantBody)
		}
	}
}

func TestCallHonorsContext(t *testing.T) {
	ep := Define[searchReq, searchResp]("POST", "/api/slow")
	started := make(chan struct{})
	serverDone := make(chan error, 1)
	mux := http.NewServeMux()
	Handle(mux, ep, func(ctx context.Context, req searchReq) (searchResp, error) {
		close(started)
		select {
		case <-ctx.Done():
			serverDone <- ctx.Err()
		case <-time.After(5 * time.Second):
			serverDone <- nil
		}
		return searchResp{}, nil
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	DefaultBaseURL = ts.URL
	defer func() { DefaultBaseURL = "" }()

	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	if _, err := ep.Call(ctx, searchReq{}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("Call error = %v, want context canceled", err)
	}
	if err := <-serverDone; err == nil {
		t.Error("server handler kept running after the client cancelled")
	}
}
