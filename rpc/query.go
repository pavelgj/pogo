package rpc

import (
	"context"
	"sync"
	"time"

	"github.com/pavelgj/pogo/ui"
)

// QueryOptions configures UseQuery.
type QueryOptions[Resp any] struct {
	// Initial seeds Data and skips the first fetch, e.g. with loader data that
	// the server already rendered. Later request changes still fetch.
	Initial *Resp
	// Interval refetches every Interval while the component is mounted; 0
	// disables polling. Polling pauses while the page is hidden and refetches
	// as soon as it is visible again.
	Interval time.Duration
}

// Query is the state of a UseQuery call for the current render.
type Query[Resp any] struct {
	// Data is the latest successful response. While a changed request loads,
	// Data keeps the previous response so lists don't blank out mid-search.
	Data Resp
	// Err is the error of the latest completed fetch (nil after a success).
	Err error
	// Loading is true until the first response for the current request.
	Loading bool
	// Fetching is true while any fetch is in flight, including polls and Refetch.
	Fetching bool

	refetch func()
}

// Refetch fetches the current request again, superseding any fetch in flight.
func (q *Query[Resp]) Refetch() {
	if q != nil && q.refetch != nil {
		q.refetch()
	}
}

type queryState[Resp any] struct {
	data     Resp
	err      error
	loading  bool
	fetching bool
}

// queryCtl is shared by renders, effects and fetch goroutines.
type queryCtl[Req any] struct {
	mu     sync.Mutex
	seq    int
	cancel context.CancelFunc
	req    Req
	alive  bool
}

// UseQuery fetches ep with req when the component mounts and whenever req
// changes (compared like UseEffect deps), and optionally polls:
//
//	procs := rpc.UseQuery(c, shared.ProcessesRPC, shared.ProcessFilter{Sort: sort},
//		rpc.QueryOptions[shared.ProcessList]{Initial: &p.Procs, Interval: 2 * time.Second})
//	if procs.Err != nil { ... }
//	rows := procs.Data.Items
//
// Only the latest fetch can update state: a newer request, poll or Refetch
// cancels the older one, so out-of-order responses are dropped. Unmounting
// cancels the fetch in flight. Under rpc.Mock fetches complete synchronously,
// and polling follows uitest.WithClock.
func UseQuery[Req, Resp any](c *ui.Ctx, ep Endpoint[Req, Resp], req Req, opts ...QueryOptions[Resp]) *Query[Resp] {
	var opt QueryOptions[Resp]
	if len(opts) > 0 {
		opt = opts[0]
	}
	init := queryState[Resp]{loading: opt.Initial == nil}
	if opt.Initial != nil {
		init.data = *opt.Initial
	}
	st, update := c.UseStateFunc(init)
	ctlRef := c.UseRef[*queryCtl[Req]](nil)
	if ctlRef.Current == nil {
		ctlRef.Current = &queryCtl[Req]{}
	}
	ctl := ctlRef.Current
	ctl.mu.Lock()
	ctl.req = req
	ctl.mu.Unlock()

	fetch := func(markLoading bool) {
		ctx, cancel := context.WithCancel(context.Background())
		ctl.mu.Lock()
		if ctl.cancel != nil {
			ctl.cancel()
		}
		ctl.seq++
		seq, r := ctl.seq, ctl.req
		ctl.cancel = cancel
		ctl.mu.Unlock()
		update(func(s queryState[Resp]) queryState[Resp] {
			s.fetching = true
			s.loading = s.loading || markLoading
			return s
		})
		finish := func() {
			resp, err := ep.Call(ctx, r)
			ctl.mu.Lock()
			live := ctl.alive && seq == ctl.seq
			if live {
				ctl.cancel = nil
			}
			ctl.mu.Unlock()
			cancel()
			if !live {
				return
			}
			update(func(s queryState[Resp]) queryState[Resp] {
				s.fetching, s.loading, s.err = false, false, err
				if err == nil {
					s.data = resp
				}
				return s
			})
		}
		if shouldRunSync(ep.Method, ep.Path) {
			finish()
			return
		}
		go finish()
	}

	c.UseEffect(func() func() {
		ctl.mu.Lock()
		ctl.alive = true
		ctl.mu.Unlock()
		return func() {
			ctl.mu.Lock()
			ctl.alive = false
			if ctl.cancel != nil {
				ctl.cancel()
				ctl.cancel = nil
			}
			ctl.mu.Unlock()
		}
	})

	skipFirst := c.UseRef(opt.Initial != nil)
	c.UseEffect(func() func() {
		if skipFirst.Current {
			skipFirst.Current = false
			return nil
		}
		fetch(true)
		return nil
	}, req)

	visible := usePageVisible(c)
	interval := opt.Interval
	if !visible {
		interval = 0
	}
	c.UseInterval(interval, func() { fetch(false) })
	wasHidden := c.UseRef(false)
	c.UseEffect(func() func() {
		if visible && wasHidden.Current && opt.Interval > 0 {
			fetch(false)
		}
		wasHidden.Current = !visible
		return nil
	}, visible)

	return &Query[Resp]{
		Data:     st.data,
		Err:      st.err,
		Loading:  st.loading,
		Fetching: st.fetching,
		refetch:  func() { fetch(false) },
	}
}
