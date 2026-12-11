package rpc

import (
	"context"
	"errors"
	"sync"

	"github.com/pavelgj/pogo/wire"
)

// Mocks are untagged (and use wire instead of encoding/json) so they work the same in
// native tests and in GOOS=js GOARCH=wasm tests of client code.

type mockHandler func(ctx context.Context, payload []byte) (int, []byte, error)

var (
	mockMu sync.RWMutex
	mocks  = make(map[string]mockHandler)
)

func mockKey(method, path string) string {
	return method + " " + path
}

type cleanupT interface {
	Cleanup(func())
}

// Mock intercepts Endpoint.Call (and rpc.UseMutation) in tests without starting an HTTP
// server. Mocked mutations run synchronously so tests stay deterministic. The mock is
// removed (or the previous one restored) when t finishes.
func Mock[Req, Resp any](t cleanupT, ep Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error)) {
	key := mockKey(ep.Method, ep.Path)
	h := func(ctx context.Context, payload []byte) (int, []byte, error) {
		var req Req
		if len(payload) > 0 {
			if err := wire.Unmarshal(payload, &req); err != nil {
				b, _ := wire.Marshal(errorBody{Error: err.Error()})
				return 400, b, nil
			}
		}
		resp, err := fn(ctx, req)
		if err != nil {
			status := 400
			msg := err.Error()
			var he *HTTPError
			if errors.As(err, &he) && he.Status > 0 {
				status = he.Status
				msg = he.Error()
			}
			b, _ := wire.Marshal(errorBody{Error: msg})
			return status, b, nil
		}
		b, err := wire.Marshal(resp)
		if err != nil {
			return 500, nil, err
		}
		return 200, b, nil
	}

	mockMu.Lock()
	prev, hadPrev := mocks[key]
	mocks[key] = h
	mockMu.Unlock()

	if t != nil {
		t.Cleanup(func() {
			mockMu.Lock()
			if hadPrev {
				mocks[key] = prev
			} else {
				delete(mocks, key)
			}
			mockMu.Unlock()
		})
	}
}

func lookupMock(method, path string) (mockHandler, bool) {
	mockMu.RLock()
	h, ok := mocks[mockKey(method, path)]
	mockMu.RUnlock()
	return h, ok
}

func shouldRunSync(method, path string) bool {
	_, ok := lookupMock(method, path)
	return ok
}

// sendRequest routes a call to a registered mock, or to the platform transport.
func sendRequest(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	if h, ok := lookupMock(method, path); ok {
		return h(ctx, payload)
	}
	return doJSONRequest(ctx, method, path, payload)
}
