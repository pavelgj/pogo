//go:build !(js && wasm)

package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// DefaultBaseURL can be set in tests to point Endpoint.Call at an httptest.Server.
var DefaultBaseURL = ""

// DefaultHTTPClient is used by Endpoint.Call on non-WASM targets.
var DefaultHTTPClient = http.DefaultClient

type responseWriterKey struct{}

// WithResponseWriter attaches an http.ResponseWriter to ctx so RPC handlers and
// route loaders can set cookies or response headers via SetCookie / SetHeader.
func WithResponseWriter(ctx context.Context, w http.ResponseWriter) context.Context {
	return context.WithValue(ctx, responseWriterKey{}, w)
}

// ResponseWriter returns the http.ResponseWriter associated with ctx, if present.
func ResponseWriter(ctx context.Context) (http.ResponseWriter, bool) {
	w, ok := ctx.Value(responseWriterKey{}).(http.ResponseWriter)
	return w, ok && w != nil
}

// SetCookie writes a Set-Cookie header on the active HTTP response for ctx.
func SetCookie(ctx context.Context, c *http.Cookie) {
	if w, ok := ResponseWriter(ctx); ok && c != nil {
		http.SetCookie(w, c)
	}
}

// SetHeader sets a response header on the active HTTP response for ctx.
func SetHeader(ctx context.Context, key, value string) {
	if w, ok := ResponseWriter(ctx); ok {
		w.Header().Set(key, value)
	}
}

func doJSONRequest(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	var bodyReader io.Reader
	if method != http.MethodGet && method != http.MethodHead && len(payload) > 0 {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, DefaultBaseURL+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for k, v := range ExtraHeaders() {
		req.Header.Set(k, v)
	}

	resp, err := DefaultHTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, data, nil
}

// allowedMethods tracks the methods registered per RPC path on each mux, so a request
// with the wrong method gets a JSON 405 instead of falling through to a catch-all "/"
// page handler (which ServeMux would otherwise prefer over its built-in 405).
var (
	allowedMu      sync.Mutex
	allowedMethods = map[*http.ServeMux]map[string][]string{}
)

func registerMethod(mux *http.ServeMux, method, path string) {
	allowedMu.Lock()
	defer allowedMu.Unlock()
	byPath := allowedMethods[mux]
	if byPath == nil {
		byPath = map[string][]string{}
		allowedMethods[mux] = byPath
	}
	_, seen := byPath[path]
	byPath[path] = append(byPath[path], method)
	if seen {
		return
	}
	// The method-less pattern is less specific than "METHOD /path", so it only sees
	// requests whose method was not registered.
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		allowedMu.Lock()
		allow := strings.Join(allowedMethods[mux][path], ", ")
		allowedMu.Unlock()
		w.Header().Set("Allow", allow)
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
	})
}

// Handle registers a typed RPC handler on mux for ep. Requests to ep.Path with any
// other method get 405 with an Allow header.
func Handle[Req, Resp any](mux *http.ServeMux, ep Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error)) {
	pattern := ep.Path
	if ep.Method != "" {
		pattern = fmt.Sprintf("%s %s", ep.Method, ep.Path)
		registerMethod(mux, ep.Method, ep.Path)
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if r.Body != nil && r.ContentLength != 0 {
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
				writeJSONError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
				return
			}
		}
		resp, err := fn(WithResponseWriter(r.Context(), w), req)
		if err != nil {
			status := http.StatusBadRequest
			msg := err.Error()
			var he *HTTPError
			if errors.As(err, &he) && he.Status > 0 {
				status = he.Status
				msg = he.Error()
			}
			writeJSONError(w, status, msg)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: msg})
}
