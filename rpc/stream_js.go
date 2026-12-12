//go:build js && wasm

package rpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"syscall/js"
)

type awaitResult struct {
	v   js.Value
	err error
}

// await blocks the calling goroutine until promise settles.
func await(promise js.Value) (js.Value, error) {
	ch := make(chan awaitResult, 1)
	onOK := js.FuncOf(func(_ js.Value, args []js.Value) any {
		v := js.Undefined()
		if len(args) > 0 {
			v = args[0]
		}
		ch <- awaitResult{v: v}
		return nil
	})
	onErr := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- awaitResult{err: errors.New(jsErrMsg(args))}
		return nil
	})
	defer onOK.Release()
	defer onErr.Release()
	promise.Call("then", onOK, onErr)
	r := <-ch
	return r.v, r.err
}

// doStreamRequest reads the response body incrementally via
// response.body.getReader(), so chunks reach onEvent as they arrive.
func doStreamRequest(ctx context.Context, method, path string, payload []byte, onEvent func([]byte) error) (int, []byte, error) {
	headers := js.Global().Get("Object").New()
	headers.Set("Content-Type", "application/json")
	headers.Set("Accept", "text/event-stream")
	for k, v := range ExtraHeaders() {
		headers.Set(k, v)
	}
	opts := js.Global().Get("Object").New()
	opts.Set("method", method)
	opts.Set("headers", headers)
	opts.Set("credentials", "same-origin")
	target, body := requestTarget(method, path, payload)
	if len(body) > 0 {
		opts.Set("body", string(body))
	}
	// Aborting rejects whichever promise is pending (fetch or reader.read), which
	// unblocks await, and closes the connection so the server's send fails.
	abort := js.Global().Get("AbortController").New()
	opts.Set("signal", abort.Get("signal"))
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-ctx.Done():
			abort.Call("abort")
		case <-finished:
		}
	}()
	fail := func(status int, err error) (int, []byte, error) {
		if ctx.Err() != nil {
			return status, nil, ctx.Err()
		}
		return status, nil, err
	}

	resp, err := await(js.Global().Call("fetch", target, opts))
	if err != nil {
		return fail(0, err)
	}
	status := resp.Get("status").Int()
	if status < 200 || status >= 300 {
		text, err := await(resp.Call("text"))
		if err != nil {
			return fail(status, err)
		}
		return status, []byte(text.String()), nil
	}
	ct := resp.Get("headers").Call("get", "Content-Type")
	ctStr := ""
	if ct.Type() == js.TypeString {
		ctStr = ct.String()
	}
	if !isEventStream(ctStr) {
		return status, nil, fmt.Errorf("rpc: %s %s: expected text/event-stream, got %q", method, path, ctStr)
	}

	stream := resp.Get("body")
	if stream.IsNull() || stream.IsUndefined() {
		// No streaming body support: fall back to reading it whole.
		text, err := await(resp.Call("text"))
		if err != nil {
			return fail(status, err)
		}
		return status, nil, feedAll(func() ([]byte, error) { return []byte(text.String()), io.EOF }, onEvent)
	}
	reader := stream.Call("getReader")
	var buf []byte
	err = feedAll(func() ([]byte, error) {
		res, err := await(reader.Call("read"))
		if err != nil {
			return nil, err
		}
		if res.Get("done").Bool() {
			return nil, io.EOF
		}
		value := res.Get("value")
		n := value.Get("length").Int()
		if cap(buf) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		js.CopyBytesToGo(buf, value)
		return buf, nil
	}, onEvent)
	if err != nil {
		// Stopped early (in-band error or decode failure): release the body.
		abort.Call("abort")
		return fail(status, err)
	}
	return status, nil, nil
}
