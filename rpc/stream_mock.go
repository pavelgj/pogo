package rpc

import (
	"context"
	"errors"

	"github.com/pavelgj/pogo/wire"
)

var streamMocks = make(map[string]streamTransport) // guarded by mockMu

// MockStream intercepts StreamEndpoint.Stream (and rpc.UseStream) in tests, the
// way Mock does for Call. fn has HandleStream's signature; it runs synchronously
// on the caller's goroutine, and every chunk and the result round-trip through
// the wire encoding and SSE framing, so encoding bugs show up in tests:
//
//	rpc.MockStream(t, shared.ChatRPC, func(ctx context.Context, req ChatReq, send func(ChatChunk) error) (ChatResp, error) {
//		send(ChatChunk{Text: "Hel"})
//		send(ChatChunk{Text: "lo"})
//		return ChatResp{SessionID: "s1"}, nil
//	})
//
// Errors behave like the server: before the first send they arrive with their
// status (StatusError's, or 400 for plain errors, as in Mock), after it in-band.
func MockStream[Req, Chunk, Resp any](t cleanupT, ep StreamEndpoint[Req, Chunk, Resp], fn func(context.Context, Req, func(Chunk) error) (Resp, error)) {
	key := mockKey(ep.Method, ep.Path)
	h := func(ctx context.Context, _, _ string, payload []byte, onEvent func([]byte) error) (int, []byte, error) {
		var req Req
		if len(payload) > 0 {
			if err := wire.Unmarshal(payload, &req); err != nil {
				b, _ := wire.Marshal(errorBody{Error: err.Error()})
				return 400, b, nil
			}
		}
		var p sseParser
		var stopErr error
		started := false
		deliver := func(ev []byte) error {
			if stopErr != nil {
				return stopErr
			}
			if err := p.feed(ev, onEvent); err != nil {
				stopErr = err
			}
			return stopErr
		}
		send := func(ch Chunk) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			ev, err := messageEvent(ch)
			if err != nil {
				return err
			}
			started = true
			return deliver(ev)
		}

		resp, err := fn(ctx, req, send)
		switch {
		case stopErr != nil:
		case err != nil:
			status, msg := mockErrorStatus(err)
			if !started {
				b, _ := wire.Marshal(errorBody{Error: msg})
				return status, b, nil
			}
			deliver(errorEvent(status, msg))
		default:
			ev, err := resultEvent(resp)
			if err != nil {
				return 0, nil, err
			}
			deliver(ev)
		}
		if stopErr != nil && !errors.Is(stopErr, errStreamDone) {
			return 200, nil, stopErr
		}
		return 200, nil, nil
	}

	mockMu.Lock()
	prev, hadPrev := streamMocks[key]
	streamMocks[key] = h
	mockMu.Unlock()

	if t != nil {
		t.Cleanup(func() {
			mockMu.Lock()
			if hadPrev {
				streamMocks[key] = prev
			} else {
				delete(streamMocks, key)
			}
			mockMu.Unlock()
		})
	}
}

func lookupStreamMock(method, path string) (streamTransport, bool) {
	mockMu.RLock()
	h, ok := streamMocks[mockKey(method, path)]
	mockMu.RUnlock()
	return h, ok
}

// mockErrorStatus maps a mock handler error to a status and message: StatusError
// keeps its status, anything else is a 400 with the error text.
func mockErrorStatus(err error) (int, string) {
	var he *HTTPError
	if errors.As(err, &he) && he.Status > 0 {
		return he.Status, he.Error()
	}
	return 400, err.Error()
}
