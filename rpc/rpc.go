package rpc

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/pavelgj/pogo/internal/qs"
	"github.com/pavelgj/pogo/wire"
)

var (
	headerMu       sync.RWMutex
	headerProvider func() map[string]string
)

// SetHeaderProvider registers a callback that returns extra HTTP headers (such as
// "Authorization": "Bearer ...") to attach to every outgoing RPC and client-side
// navigation request.
func SetHeaderProvider(fn func() map[string]string) {
	headerMu.Lock()
	headerProvider = fn
	headerMu.Unlock()
}

// ExtraHeaders returns a copy of the headers produced by the registered provider, if any.
func ExtraHeaders() map[string]string {
	headerMu.RLock()
	fn := headerProvider
	headerMu.RUnlock()
	if fn == nil {
		return nil
	}
	h := fn()
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	maps.Copy(out, h)
	return out
}

// Endpoint describes a typed JSON RPC endpoint shared between server and client.
type Endpoint[Req, Resp any] struct {
	Method string
	Path   string
}

// Define declares a typed RPC endpoint. method must be GET, POST, PUT, PATCH or
// DELETE; it panics otherwise, since a method-less endpoint would accept GET and
// GET requests skip the JSON Content-Type check and cross-origin protection.
// GET endpoints must therefore be free of side effects: a cross-site page can
// trigger them with a plain link or <img>.
func Define[Req, Resp any](method, path string) Endpoint[Req, Resp] {
	checkMethod(method, path)
	return Endpoint[Req, Resp]{
		Method: method,
		Path:   path,
	}
}

func checkMethod(method, path string) {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
		return
	}
	panic(fmt.Sprintf("pogo: rpc endpoint (%q, %q): method must be one of GET, POST, PUT, PATCH, DELETE", method, path))
}

// HTTPError represents an RPC failure carrying an explicit HTTP status code.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("rpc error (HTTP %d)", e.Status)
}

// StatusError creates an *HTTPError from an RPC handler so the server responds
// with status (e.g. 400, 401, 403, 404, 422) and msg. Any other error becomes a 500,
// with its message hidden from the client unless HandlerOptions.ExposeErrors is set.
func StatusError(status int, msg string) error {
	return &HTTPError{Status: status, Message: msg}
}

type errorBody struct {
	Error string `json:"error"`
}

// requestTarget returns the URL and body to send. GET and HEAD can't carry a
// body through fetch, so their request travels as JSON in the q query parameter
// (left out when Req encodes to {} or null, e.g. struct{}).
func requestTarget(method, path string, payload []byte) (string, []byte) {
	if method != "GET" && method != "HEAD" {
		return path, payload
	}
	switch string(payload) {
	case "", "{}", "null":
		return path, nil
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "q=" + qs.Escape(string(payload)), nil
}

// Call invokes the RPC endpoint over HTTP (using browser fetch in WASM, or net/http/mocks in native Go).
func (e Endpoint[Req, Resp]) Call(ctx context.Context, req Req) (Resp, error) {
	var zero Resp
	payload, err := wire.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("rpc: marshal request: %w", err)
	}

	status, body, err := sendRequest(ctx, e.Method, e.Path, payload)
	if err != nil {
		return zero, err
	}
	if status < 200 || status >= 300 {
		var eb errorBody
		if wire.Unmarshal(body, &eb) == nil && eb.Error != "" {
			return zero, &HTTPError{Status: status, Message: eb.Error}
		}
		return zero, &HTTPError{Status: status, Message: fmt.Sprintf("rpc: %s %s failed with status %d", e.Method, e.Path, status)}
	}

	var resp Resp
	if len(body) > 0 {
		if err := wire.Unmarshal(body, &resp); err != nil {
			return zero, fmt.Errorf("rpc: decode response: %w", err)
		}
	}
	return resp, nil
}
