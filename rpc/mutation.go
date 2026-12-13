package rpc

import (
	"context"
	"sync"

	"github.com/pavelgj/pogo/ui"
)

// Mutation tracks the pending/error state of a typed RPC endpoint inside a component.
type Mutation[Req, Resp any] struct {
	// Pending is true while at least one Run is in flight.
	Pending bool
	// Err is the error of the most recent completed Run (nil on success).
	Err    error
	run    func(req Req, onSuccess func(Resp))
	cancel func()
}

// Run invokes the RPC endpoint with req and calls onSuccess if the call succeeds
// while the owning component is still mounted. Runs may overlap; each one gets
// its own context, cancelled by Cancel or when the component unmounts.
func (m *Mutation[Req, Resp]) Run(req Req, onSuccess func(Resp)) {
	if m != nil && m.run != nil {
		m.run(req, onSuccess)
	}
}

// Cancel aborts every in-flight Run. Cancelled runs don't call onSuccess and
// don't set Err.
func (m *Mutation[Req, Resp]) Cancel() {
	if m != nil && m.cancel != nil {
		m.cancel()
	}
}

// inflight tracks a component's running calls. finish runs on its own goroutine
// (truly parallel in native tests), hence the mutex.
type inflight struct {
	mu      sync.Mutex
	closed  bool // the component unmounted
	next    int
	cancels map[int]context.CancelFunc
}

func newInflight() *inflight {
	return &inflight{cancels: map[int]context.CancelFunc{}}
}

// start registers a call. It returns ok=false after close: a handler that fires
// after unmount sends nothing and reports nothing.
func (f *inflight) start() (id int, ctx context.Context, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	id = f.next
	f.next++
	f.cancels[id] = cancel
	return id, ctx, true
}

// done removes call id and reports whether it was still live (not cancelled)
// and how many calls remain.
func (f *inflight) done(id int) (live bool, remaining int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cancel, live := f.cancels[id]
	if live {
		cancel()
		delete(f.cancels, id)
	}
	return live, len(f.cancels)
}

// live reports whether call id is still running and not cancelled.
func (f *inflight) live(id int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.cancels[id]
	return ok
}

func (f *inflight) cancelAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelAllLocked()
}

func (f *inflight) cancelAllLocked() {
	for id, cancel := range f.cancels {
		cancel()
		delete(f.cancels, id)
	}
}

// open undoes close, for an effect that re-runs on the same instance.
func (f *inflight) open() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = false
}

// close cancels every call and makes later ones dead on arrival.
func (f *inflight) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.cancelAllLocked()
}

// isClosed reports whether the component unmounted.
func (f *inflight) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

// UseMutation binds a typed RPC endpoint to component hook state (Pending, Err).
// Unmounting the component cancels in-flight calls (the browser aborts the fetch,
// so the server sees a cancelled request context).
func UseMutation[Req, Resp any](c *ui.Ctx, ep Endpoint[Req, Resp]) *Mutation[Req, Resp] {
	pending, setPending := c.UseState(false)
	errVal, setErr := c.UseState[error](nil)
	calls := c.UseRef(newInflight())

	c.UseEffect(func() func() {
		calls.Current.open()
		return calls.Current.close
	})

	exec := func(req Req, onSuccess func(Resp)) {
		f := calls.Current
		id, ctx, ok := f.start()
		if !ok {
			return
		}
		setPending(true)
		setErr(nil)
		finish := func() {
			resp, err := ep.Call(ctx, req)
			live, remaining := f.done(id)
			// Cancelled (by Cancel or unmount): the caller asked us to stop caring.
			if !live {
				return
			}
			setPending(remaining > 0)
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
		cancel: func() {
			calls.Current.cancelAll()
			if !calls.Current.isClosed() {
				setPending(false)
			}
		},
	}
}
