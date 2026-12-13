//go:build !(js && wasm)

package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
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
	target, body := requestTarget(method, path, payload)
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, DefaultBaseURL+target, bodyReader)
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

// DefaultMaxBodyBytes is the request body cap used when HandlerOptions.MaxBodyBytes is 0.
const DefaultMaxBodyBytes int64 = 1 << 20

// HandlerOptions tunes how HandleWithOptions decodes requests and reports errors.
type HandlerOptions struct {
	// MaxBodyBytes caps the JSON request body (or a GET's ?q=); larger requests
	// get 413. 0 means DefaultMaxBodyBytes and a negative value disables the limit.
	MaxBodyBytes int64
	// ExposeErrors sends untyped handler errors to the client verbatim (meant for
	// development). Otherwise clients get a generic "Internal server error" and the
	// error is logged. *HTTPError messages (see StatusError) are always sent as is.
	ExposeErrors bool
}

// Handle registers a typed RPC handler on mux for ep with default HandlerOptions.
// Requests to ep.Path with any other method get 405 with an Allow header.
func Handle[Req, Resp any](mux *http.ServeMux, ep Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error)) {
	HandleWithOptions(mux, ep, fn, HandlerOptions{})
}

// HandleWithOptions is Handle with explicit HandlerOptions.
//
// GET/HEAD requests carry Req as JSON in the q query parameter (?q={"id":1}), which
// is what Endpoint.Call sends. Other methods send it as the body and must use
// Content-Type: application/json (a bare `curl -d` gets 415). Besides
// matching what Endpoint.Call sends, this keeps plain HTML forms (which can only send
// form-encoded or text/plain bodies) from triggering RPCs cross-site without a CORS
// preflight.
func HandleWithOptions[Req, Resp any](mux *http.ServeMux, ep Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error), opts HandlerOptions) {
	// Endpoint can be built as a literal, bypassing Define's check.
	checkMethod(ep.Method, ep.Path)
	pattern := fmt.Sprintf("%s %s", ep.Method, ep.Path)
	registerMethod(mux, ep.Method, ep.Path)
	limit := opts.MaxBodyBytes
	if limit == 0 {
		limit = DefaultMaxBodyBytes
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		// RPC responses are usually per-user; a handler opts into caching with
		// SetHeader, which runs later and overrides this.
		w.Header().Set("Cache-Control", "no-store")
		var req Req
		if !decodeRequest(w, r, limit, &req) {
			return
		}
		resp, err := fn(WithResponseWriter(r.Context(), w), req)
		if err != nil {
			status, msg := errorStatus(r, err, opts)
			writeJSONError(w, status, msg)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}

// decodeRequest reads Req from ?q= (GET/HEAD) or the JSON body, writing the error
// response and returning false on failure.
func decodeRequest(w http.ResponseWriter, r *http.Request, limit int64, req any) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		// Endpoint.Call sends GET requests as ?q=<json> (see requestTarget), or no
		// ?q= at all for a zero Req. The body is never read: caches key GETs on the
		// URL alone, so a decoded body would let one client poison another's
		// cached response.
		if r.ContentLength != 0 {
			writeJSONError(w, http.StatusBadRequest, r.Method+" requests must not have a body; send the request as ?q=")
			return false
		}
		q, ok := r.URL.Query()["q"]
		if !ok {
			return true
		}
		if limit > 0 && int64(len(q[0])) > limit {
			writeJSONError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request exceeds %d bytes", limit))
			return false
		}
		if status, msg := decodeJSONBody(strings.NewReader(q[0]), req); status != 0 {
			writeJSONError(w, status, msg)
			return false
		}
		return true
	}
	if !isJSONContentType(r.Header.Get("Content-Type")) {
		writeJSONError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	if r.Body != nil && r.ContentLength != 0 {
		body := r.Body
		if limit > 0 {
			body = http.MaxBytesReader(w, r.Body, limit)
		}
		if status, msg := decodeJSONBody(body, req); status != 0 {
			writeJSONError(w, status, msg)
			return false
		}
	}
	return true
}

// errorStatus maps a handler error to the status and message sent to the client:
// *HTTPError as is, anything else a 500 whose text is logged and masked unless
// opts.ExposeErrors.
func errorStatus(r *http.Request, err error, opts HandlerOptions) (int, string) {
	var he *HTTPError
	if errors.As(err, &he) && he.Status > 0 {
		return he.Status, he.Error()
	}
	if opts.ExposeErrors {
		return http.StatusInternalServerError, err.Error()
	}
	log.Printf("pogo: rpc %s %s: %v", r.Method, r.URL.Path, err)
	return http.StatusInternalServerError, "Internal server error"
}

func isJSONContentType(v string) bool {
	mt, _, err := mime.ParseMediaType(v)
	return err == nil && mt == "application/json"
}

// decodeJSONBody decodes exactly one JSON value into dst. It returns a non-zero HTTP
// status on failure: 413 for oversized bodies, 400 for malformed JSON or trailing data
// after the value (which json.Decoder alone would silently ignore). An empty body
// leaves dst at its zero value.
func decodeJSONBody(body io.Reader, dst any) (int, string) {
	dec := json.NewDecoder(body)
	err := dec.Decode(dst)
	if err == nil {
		if _, err = dec.Token(); err == io.EOF {
			return 0, ""
		}
		if err == nil {
			err = errors.New("unexpected data after JSON value")
		}
	} else if err == io.EOF {
		return 0, ""
	}
	if mbe := (*http.MaxBytesError)(nil); errors.As(err, &mbe) {
		return http.StatusRequestEntityTooLarge, fmt.Sprintf("request body exceeds %d bytes", mbe.Limit)
	}
	return http.StatusBadRequest, "invalid JSON body: " + err.Error()
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: msg})
}
