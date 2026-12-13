package rpc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/pavelgj/pogo/wire"
)

// StreamEndpoint describes a typed streaming RPC: the handler sends any number of
// Chunk values, then returns a final Resp (use struct{} when there is none).
type StreamEndpoint[Req, Chunk, Resp any] struct {
	Method string
	Path   string
}

// DefineStream declares a streaming RPC endpoint shared by server and client:
//
//	var ChatRPC = rpc.DefineStream[ChatReq, ChatChunk, ChatResp]("POST", "/api/chat")
//
// Requests travel exactly like Define's (JSON body, or ?q= for GET, with the
// same GET caveats); the response is a text/event-stream. See HandleStream,
// StreamEndpoint.Stream and UseStream.
func DefineStream[Req, Chunk, Resp any](method, path string) StreamEndpoint[Req, Chunk, Resp] {
	checkMethod(method, path)
	return StreamEndpoint[Req, Chunk, Resp]{Method: method, Path: path}
}

// Wire protocol. Once the handler sends its first chunk, the response is a 200
// text/event-stream of SSE events whose data is one of (keys as in Genkit's
// streaming flows):
//
//	{"message": <Chunk>}
//	{"result": <Resp>}                              (last event on success)
//	{"error": {"status": 500, "message": "..."}}    (last event on failure)
//
// A handler that fails before sending anything gets a plain JSON error with the
// real status code instead, like Endpoint.Call. Comment lines (": keepalive")
// are ignored.
type streamEvent struct {
	Message wire.RawMessage   `json:"message,omitempty"`
	Result  wire.RawMessage   `json:"result,omitempty"`
	Error   *streamEventError `json:"error,omitempty"`
}

type streamEventError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// errStreamDone stops the transport after the terminal event.
var errStreamDone = errors.New("rpc: stream done")

// encodeStreamEvent renders one SSE event. JSON from wire.Marshal is a single
// line, so it fits in one data: field.
func encodeStreamEvent(ev streamEvent) ([]byte, error) {
	data, err := wire.Marshal(ev)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(data)+8)
	out = append(out, "data: "...)
	out = append(out, data...)
	return append(out, '\n', '\n'), nil
}

func messageEvent[Chunk any](ch Chunk) ([]byte, error) {
	raw, err := wire.Marshal(ch)
	if err != nil {
		return nil, fmt.Errorf("rpc: encode chunk: %w", err)
	}
	return encodeStreamEvent(streamEvent{Message: raw})
}

func resultEvent[Resp any](resp Resp) ([]byte, error) {
	raw, err := wire.Marshal(resp)
	if err != nil {
		return nil, fmt.Errorf("rpc: encode result: %w", err)
	}
	return encodeStreamEvent(streamEvent{Result: raw})
}

func errorEvent(status int, msg string) []byte {
	b, _ := encodeStreamEvent(streamEvent{Error: &streamEventError{Status: status, Message: msg}})
	return b
}

// sseParser splits a text/event-stream into event data payloads. It handles
// events split across reads, CRLF/CR line endings, multi-line data and comments;
// other fields (event, id, retry) are ignored since pogo doesn't send them.
// maxSSEEvent caps one event (its data plus any partial line) so a broken or
// hostile server can't grow client memory without bound. Chunks are JSON
// values, so anything near this size is a bug rather than a payload.
const maxSSEEvent = 8 << 20

var errSSEEventTooLarge = errors.New("rpc: stream event exceeds 8 MiB")

type sseParser struct {
	line    []byte // partial line carried over between feeds
	data    []byte
	hasData bool
	skipLF  bool // last feed ended in \r, so a leading \n belongs to it
}

// feed parses p and calls emit with the data of each complete event. It stops
// at the first error emit returns.
func (s *sseParser) feed(p []byte, emit func(data []byte) error) error {
	for len(p) > 0 {
		if s.skipLF {
			s.skipLF = false
			if p[0] == '\n' {
				p = p[1:]
				continue
			}
		}
		i := bytes.IndexAny(p, "\r\n")
		if i < 0 {
			s.line = append(s.line, p...)
			return s.checkSize()
		}
		s.line = append(s.line, p[:i]...)
		if err := s.checkSize(); err != nil {
			return err
		}
		if p[i] == '\r' {
			if i+1 < len(p) {
				if p[i+1] == '\n' {
					i++
				}
			} else {
				s.skipLF = true
			}
		}
		p = p[i+1:]
		line := s.line
		s.line = s.line[:0]
		if err := s.processLine(line, emit); err != nil {
			return err
		}
	}
	return nil
}

func (s *sseParser) processLine(line []byte, emit func([]byte) error) error {
	if len(line) == 0 {
		if !s.hasData {
			return nil
		}
		data := s.data
		s.data, s.hasData = nil, false
		return emit(data)
	}
	if line[0] == ':' {
		return nil
	}
	field, value := line, []byte(nil)
	if i := bytes.IndexByte(line, ':'); i >= 0 {
		field, value = line[:i], line[i+1:]
		if len(value) > 0 && value[0] == ' ' {
			value = value[1:]
		}
	}
	if string(field) != "data" {
		return nil
	}
	if s.hasData {
		s.data = append(s.data, '\n')
	}
	s.data = append(s.data, value...)
	s.hasData = true
	return s.checkSize()
}

func (s *sseParser) checkSize() error {
	if len(s.line)+len(s.data) > maxSSEEvent {
		return errSSEEventTooLarge
	}
	return nil
}

// streamTransport sends the request. For a 2xx response it feeds every event's
// data to onEvent (stopping early, without error, when onEvent returns
// errStreamDone) and returns a nil body; otherwise it returns the whole body.
type streamTransport func(ctx context.Context, method, path string, payload []byte, onEvent func([]byte) error) (int, []byte, error)

// Stream calls the endpoint and invokes onChunk (on the calling goroutine) for
// each chunk as it arrives, then returns the final result. Cancelling ctx aborts
// the request; the server handler's send starts failing.
//
//	resp, err := shared.ChatRPC.Stream(ctx, req, func(ch shared.ChatChunk) { fmt.Print(ch.Text) })
//
// Errors the handler returns before its first chunk arrive with their HTTP
// status, later ones in-band; both surface as *HTTPError. A stream that ends
// without a result is an error wrapping io.ErrUnexpectedEOF.
func (e StreamEndpoint[Req, Chunk, Resp]) Stream(ctx context.Context, req Req, onChunk func(Chunk)) (Resp, error) {
	var zero, resp Resp
	payload, err := wire.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("rpc: marshal request: %w", err)
	}
	// Stop reading once the caller returns, e.g. after the terminal event.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	done := false
	onEvent := func(data []byte) error {
		var ev streamEvent
		if err := wire.Unmarshal(data, &ev); err != nil {
			return fmt.Errorf("rpc: decode stream event: %w", err)
		}
		switch {
		case ev.Error != nil:
			return &HTTPError{Status: ev.Error.Status, Message: ev.Error.Message}
		case ev.Result != nil:
			if err := wire.Unmarshal(ev.Result, &resp); err != nil {
				return fmt.Errorf("rpc: decode result: %w", err)
			}
			done = true
			return errStreamDone
		case ev.Message != nil:
			var ch Chunk
			if err := wire.Unmarshal(ev.Message, &ch); err != nil {
				return fmt.Errorf("rpc: decode chunk: %w", err)
			}
			if onChunk != nil {
				onChunk(ch)
			}
		}
		return nil
	}

	transport := doStreamRequest
	if h, ok := lookupStreamMock(e.Method, e.Path); ok {
		transport = h
	}
	status, body, err := transport(ctx, e.Method, e.Path, payload, onEvent)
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
	if !done {
		return zero, fmt.Errorf("rpc: %s %s: stream ended without a result: %w", e.Method, e.Path, io.ErrUnexpectedEOF)
	}
	return resp, nil
}

// isEventStream reports whether a Content-Type is text/event-stream. Hand-rolled
// so WASM builds don't pull in package mime.
func isEventStream(contentType string) bool {
	mt, _, _ := strings.Cut(contentType, ";")
	return strings.EqualFold(strings.TrimSpace(mt), "text/event-stream")
}

// feedAll is the shared read loop of both transports: it parses reads from next
// until io.EOF or until onEvent stops it.
func feedAll(next func() ([]byte, error), onEvent func([]byte) error) error {
	var p sseParser
	for {
		chunk, readErr := next()
		if len(chunk) > 0 {
			if err := p.feed(chunk, onEvent); err != nil {
				if errors.Is(err, errStreamDone) {
					return nil
				}
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
