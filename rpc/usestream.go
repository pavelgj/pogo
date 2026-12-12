package rpc

import (
	"context"

	"github.com/pavelgj/pogo/ui"
)

// Stream tracks the pending/error state of a streaming RPC endpoint inside a
// component. See UseStream.
type Stream[Req, Chunk, Resp any] struct {
	// Pending is true while at least one Run is in flight.
	Pending bool
	// Err is the error of the most recent completed Run (nil on success).
	Err    error
	run    func(req Req, onChunk func(Chunk), onDone func(Resp))
	cancel func()
}

// Run calls the endpoint with req. onChunk is called for every chunk as it
// arrives and onDone with the final result, both only while the run is live
// (not cancelled) and the component is mounted; either may be nil. Runs may
// overlap, like Mutation's; each gets its own context.
func (s *Stream[Req, Chunk, Resp]) Run(req Req, onChunk func(Chunk), onDone func(Resp)) {
	if s != nil && s.run != nil {
		s.run(req, onChunk, onDone)
	}
}

// Cancel aborts every in-flight Run: the request is aborted on the wire (so the
// server handler's send fails), no further callbacks fire and Err is not set.
func (s *Stream[Req, Chunk, Resp]) Cancel() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

// UseStream binds a streaming RPC endpoint to component hook state. Chunks
// usually go into the caller's own state, which keeps the hook agnostic of how
// they combine (append text, replace a progress value, collect rows). Use a
// functional update, since the chunk callback outlives the render it was
// created in:
//
//	text, updateText := c.UseStateFunc("")
//	chat := rpc.UseStream(c, shared.ChatRPC)
//	run := func() {
//		updateText(func(string) string { return "" })
//		chat.Run(shared.ChatReq{Prompt: prompt}, func(ch shared.ChatChunk) {
//			updateText(func(prev string) string { return prev + ch.Text })
//		}, nil)
//	}
//
// Unmounting the component cancels in-flight runs.
func UseStream[Req, Chunk, Resp any](c *ui.Ctx, ep StreamEndpoint[Req, Chunk, Resp]) *Stream[Req, Chunk, Resp] {
	pending, setPending := c.UseState(false)
	errVal, setErr := c.UseState[error](nil)
	alive := c.UseRef(true)
	calls := c.UseRef(&inflight{cancels: map[int]context.CancelFunc{}})

	c.UseEffect(func() func() {
		alive.Current = true
		return func() {
			alive.Current = false
			calls.Current.cancelAll()
		}
	})

	exec := func(req Req, onChunk func(Chunk), onDone func(Resp)) {
		f := calls.Current
		id, ctx := f.start()
		setPending(true)
		setErr(nil)
		finish := func() {
			resp, err := ep.Stream(ctx, req, func(ch Chunk) {
				if onChunk != nil && f.live(id) && alive.Current {
					onChunk(ch)
				}
			})
			live, remaining := f.done(id)
			if !live || !alive.Current {
				return
			}
			setPending(remaining > 0)
			if err != nil {
				setErr(err)
				return
			}
			if onDone != nil {
				onDone(resp)
			}
		}
		// A mocked stream runs synchronously, so tests see every chunk (and the
		// result) by the time Run returns, as with mocked mutations.
		if _, ok := lookupStreamMock(ep.Method, ep.Path); ok {
			finish()
			return
		}
		go finish()
	}

	return &Stream[Req, Chunk, Resp]{
		Pending: pending,
		Err:     errVal,
		run:     exec,
		cancel: func() {
			calls.Current.cancelAll()
			if alive.Current {
				setPending(false)
			}
		},
	}
}
