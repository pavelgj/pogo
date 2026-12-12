//go:build js && wasm

package rpc

import (
	"context"
	"errors"
	"syscall/js"
)

type fetchResult struct {
	status int
	body   []byte
	err    error
}

// doJSONRequest uses browser fetch directly so WASM bundles avoid importing net/http.
func doJSONRequest(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	ch := make(chan fetchResult, 1)

	headers := js.Global().Get("Object").New()
	headers.Set("Content-Type", "application/json")
	headers.Set("Accept", "application/json")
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
	// Aborting on ctx cancellation stops the request on the wire, so the server
	// sees a closed connection (and a cancelled r.Context()) instead of working on.
	abort := js.Global().Get("AbortController").New()
	opts.Set("signal", abort.Get("signal"))

	promise := js.Global().Call("fetch", target, opts)

	var onResp, onRespErr, onText, onTextErr js.Func
	var textBound bool
	releaseAll := func() {
		onResp.Release()
		onRespErr.Release()
		if textBound {
			onText.Release()
			onTextErr.Release()
		}
	}

	onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		resp := args[0]
		status := resp.Get("status").Int()

		onText = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			ch <- fetchResult{status: status, body: []byte(tArgs[0].String())}
			return nil
		})
		onTextErr = js.FuncOf(func(_ js.Value, eArgs []js.Value) any {
			ch <- fetchResult{err: errors.New(jsErrMsg(eArgs))}
			return nil
		})
		textBound = true
		resp.Call("text").Call("then", onText, onTextErr)
		return nil
	})
	onRespErr = js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- fetchResult{err: errors.New(jsErrMsg(args))}
		return nil
	})

	promise.Call("then", onResp, onRespErr)

	select {
	case <-ctx.Done():
		// abort() rejects the pending promise, which feeds ch; release the callbacks then.
		abort.Call("abort")
		go func() {
			<-ch
			releaseAll()
		}()
		return 0, nil, ctx.Err()
	case res := <-ch:
		releaseAll()
		return res.status, res.body, res.err
	}
}

func jsErrMsg(args []js.Value) string {
	if len(args) == 0 {
		return "fetch failed"
	}
	if msg := args[0].Get("message"); msg.Type() == js.TypeString {
		return msg.String()
	}
	return args[0].String()
}
