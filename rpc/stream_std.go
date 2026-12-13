//go:build !(js && wasm)

package rpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"runtime/debug"
	"sync"
	"time"
)

// streamKeepalive is how long a stream may sit idle before the server writes an
// SSE comment, so proxies and load balancers don't drop a slow handler (e.g. an
// LLM thinking before its first token). The idle clock starts when the handler
// does, so a handler that is slow to send its first chunk also gets keepalives
// (the first one commits the SSE headers). A var so tests can shorten it.
var streamKeepalive = 15 * time.Second

// HandleStream registers a streaming RPC handler on mux for ep with default
// HandlerOptions. fn calls send for each chunk; send fails once the client has
// gone away (ctx is cancelled too), so long-running handlers should stop on its
// error. Returning a value ends the stream with a result event.
//
//	rpc.HandleStream(mux, shared.ChatRPC, func(ctx context.Context, req shared.ChatReq, send func(shared.ChatChunk) error) (shared.ChatResp, error) {
//		for tok := range tokens(ctx, req.Prompt) {
//			if err := send(shared.ChatChunk{Text: tok}); err != nil {
//				return shared.ChatResp{}, err
//			}
//		}
//		return shared.ChatResp{}, nil
//	})
//
// Errors returned before the first send become a normal JSON error response with
// the real status code; later ones are sent in-band. SetCookie and SetHeader only
// take effect before the first send, since that commits the response headers. A
// handler that stays silent for 15s gets a keepalive, which commits them too.
func HandleStream[Req, Chunk, Resp any](mux *http.ServeMux, ep StreamEndpoint[Req, Chunk, Resp], fn func(context.Context, Req, func(Chunk) error) (Resp, error)) {
	HandleStreamWithOptions(mux, ep, fn, HandlerOptions{})
}

// HandleStreamWithOptions is HandleStream with explicit HandlerOptions. Requests
// are decoded exactly like HandleWithOptions'. Panics in fn are recovered and
// reported to the client as a 500 (masked unless ExposeErrors).
func HandleStreamWithOptions[Req, Chunk, Resp any](mux *http.ServeMux, ep StreamEndpoint[Req, Chunk, Resp], fn func(context.Context, Req, func(Chunk) error) (Resp, error), opts HandlerOptions) {
	checkMethod(ep.Method, ep.Path)
	pattern := fmt.Sprintf("%s %s", ep.Method, ep.Path)
	registerMethod(mux, ep.Method, ep.Path)
	limit := opts.MaxBodyBytes
	if limit == 0 {
		limit = DefaultMaxBodyBytes
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req Req
		if !decodeRequest(w, r, limit, &req) {
			return
		}
		ctx := WithResponseWriter(r.Context(), w)
		sw := &streamWriter{w: w, rc: http.NewResponseController(w), stop: make(chan struct{}), lastWrite: time.Now()}
		go sw.keepalive(streamKeepalive)
		send := func(ch Chunk) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			ev, err := messageEvent(ch)
			if err != nil {
				return err
			}
			return sw.write(ev)
		}

		resp, err := callStreamHandler(ctx, r, fn, req, send)
		if err != nil && r.Context().Err() != nil {
			// The client went away (typically why the handler failed): there is
			// nobody to report to, so skip the error log too.
			sw.finish(func(bool) {})
			return
		}
		if err != nil {
			status, msg := errorStatus(r, err, opts)
			sw.finish(func(started bool) {
				if started {
					sw.writeLocked(errorEvent(status, msg))
				} else {
					writeJSONError(w, status, msg)
				}
			})
			return
		}
		ev, encErr := resultEvent(resp)
		if encErr != nil {
			log.Printf("pogo: rpc %s %s: %v", r.Method, r.URL.Path, encErr)
			ev = errorEvent(http.StatusInternalServerError, "Internal server error")
		}
		sw.finish(func(started bool) {
			if !started {
				sw.startLocked()
			}
			sw.writeLocked(ev)
		})
	})
}

// callStreamHandler runs fn, turning a panic into an error so the client gets a
// proper error event instead of a truncated stream.
func callStreamHandler[Req, Chunk, Resp any](ctx context.Context, r *http.Request, fn func(context.Context, Req, func(Chunk) error) (Resp, error), req Req, send func(Chunk) error) (resp Resp, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("pogo: rpc %s %s: panic: %v\n%s", r.Method, r.URL.Path, p, debug.Stack())
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return fn(ctx, req, send)
}

// streamWriter serializes writes from the handler (send may be called from
// several goroutines) and the keepalive ticker, and commits the SSE headers on
// the first write (a chunk or a keepalive).
type streamWriter struct {
	mu        sync.Mutex
	w         http.ResponseWriter
	rc        *http.ResponseController
	started   bool
	closed    bool
	lastWrite time.Time
	stop      chan struct{}
}

var errSendAfterReturn = errors.New("rpc: send called after the stream handler returned")

func (s *streamWriter) write(ev []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errSendAfterReturn
	}
	if !s.started {
		s.startLocked()
	}
	return s.writeLocked(ev)
}

func (s *streamWriter) startLocked() {
	s.started = true
	h := s.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	// Disables response buffering in nginx (and proxies that honor it).
	h.Set("X-Accel-Buffering", "no")
	s.w.WriteHeader(http.StatusOK)
}

func (s *streamWriter) writeLocked(b []byte) error {
	s.lastWrite = time.Now()
	if _, err := s.w.Write(b); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

// finish writes the terminal response and stops further writes. The keepalive
// goroutine checks closed under the lock, so it never writes after this returns
// (writing to a ResponseWriter after the handler returns is not allowed).
func (s *streamWriter) finish(write func(started bool)) {
	s.mu.Lock()
	write(s.started)
	s.closed = true
	s.mu.Unlock()
	close(s.stop)
}

func (s *streamWriter) keepalive(interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.mu.Lock()
			if !s.closed && time.Since(s.lastWrite) >= interval {
				if !s.started {
					s.startLocked()
				}
				_ = s.writeLocked([]byte(": keepalive\n\n"))
			}
			s.mu.Unlock()
		}
	}
}

func doStreamRequest(ctx context.Context, method, path string, payload []byte, onEvent func([]byte) error) (int, []byte, error) {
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
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range ExtraHeaders() {
		req.Header.Set(k, v)
	}

	resp, err := DefaultHTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, err := io.ReadAll(resp.Body)
		return resp.StatusCode, data, err
	}
	if !isEventStream(resp.Header.Get("Content-Type")) {
		return resp.StatusCode, nil, fmt.Errorf("rpc: %s %s: expected text/event-stream, got %q", method, path, resp.Header.Get("Content-Type"))
	}
	buf := make([]byte, 32<<10)
	err = feedAll(func() ([]byte, error) {
		n, err := resp.Body.Read(buf)
		if err != nil && err != io.EOF && ctx.Err() != nil {
			err = ctx.Err()
		}
		return buf[:n], err
	}, onEvent)
	return resp.StatusCode, nil, err
}
