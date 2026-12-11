package rpc

import (
	"context"

	"github.com/pavelgj/pogo/ui"
)

// Mutation tracks the pending/error state of a typed RPC endpoint inside a component.
type Mutation[Req, Resp any] struct {
	Pending bool
	Err     error
	run     func(req Req, onSuccess func(Resp))
}

// Run invokes the RPC endpoint with req and calls onSuccess if the call succeeds
// while the owning component is still mounted.
func (m *Mutation[Req, Resp]) Run(req Req, onSuccess func(Resp)) {
	if m != nil && m.run != nil {
		m.run(req, onSuccess)
	}
}

// UseMutation binds a typed RPC endpoint to component hook state (Pending, Err)
// and safely ignores stale completions after component unmount.
func UseMutation[Req, Resp any](c *ui.Ctx, ep Endpoint[Req, Resp]) *Mutation[Req, Resp] {
	pending, setPending := c.UseState(false)
	errVal, setErr := c.UseState[error](nil)
	alive := c.UseRef(true)

	c.UseEffect(func() func() {
		alive.Current = true
		return func() { alive.Current = false }
	})

	exec := func(req Req, onSuccess func(Resp)) {
		setPending(true)
		setErr(nil)
		finish := func() {
			resp, err := ep.Call(context.Background(), req)
			if !alive.Current {
				return
			}
			setPending(false)
			if err != nil {
				setErr(err)
				return
			}
			if onSuccess != nil {
				onSuccess(resp)
			}
		}
		if shouldRunSync(ep.Method, ep.Path) {
			finish()
			return
		}
		go finish()
	}

	return &Mutation[Req, Resp]{
		Pending: pending,
		Err:     errVal,
		run:     exec,
	}
}
