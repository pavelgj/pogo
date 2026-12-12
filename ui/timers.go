package ui

import (
	"sync"
	"time"
)

// HostClock is optionally implemented by Host drivers to supply the timers
// behind UseInterval and UseTimeout, e.g. uitest's fake clock. Without it the
// runtime uses the time package. fn may run on any goroutine; state setters
// are safe to call from there.
type HostClock interface {
	AfterFunc(d time.Duration, fn func()) (stop func())
}

// UseInterval calls fn every d while the component is mounted. A d of zero or
// less pauses it. Changing d restarts the interval; changing fn does not (the
// latest fn is always called), so closures over current state are fine:
//
//	c.UseInterval(time.Second, func() { setNow(time.Now()) })
func (c *Ctx) UseInterval(d time.Duration, fn func()) {
	latest := c.useLatest(fn)
	rt := c.rt
	c.UseEffect(func() func() {
		if d <= 0 {
			return nil
		}
		return rt.every(d, latest.call)
	}, d)
}

// UseTimeout calls fn once, d after mount and again d after any of deps
// changes (the pending call is reset), which makes it a debounce:
//
//	c.UseTimeout(250*time.Millisecond, func() { setQuery(draft) }, draft)
//
// A negative d disables it. Like UseInterval, the latest fn is called.
func (c *Ctx) UseTimeout(d time.Duration, fn func(), deps ...any) {
	latest := c.useLatest(fn)
	rt := c.rt
	c.UseEffect(func() func() {
		if d < 0 {
			return nil
		}
		return rt.afterFunc(d, latest.call)
	}, append([]any{d}, deps...)...)
}

// latestFunc holds the most recent render's callback. Timers read it from
// their own goroutine, hence the mutex.
type latestFunc struct {
	mu sync.Mutex
	fn func()
}

func (l *latestFunc) call() {
	l.mu.Lock()
	fn := l.fn
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (c *Ctx) useLatest(fn func()) *latestFunc {
	l := c.UseRef[*latestFunc](nil)
	if l.Current == nil {
		l.Current = &latestFunc{}
	}
	l.Current.mu.Lock()
	l.Current.fn = fn
	l.Current.mu.Unlock()
	return l.Current
}

func (rt *Runtime) afterFunc(d time.Duration, fn func()) (stop func()) {
	if hc, ok := rt.host.(HostClock); ok {
		return hc.AfterFunc(d, fn)
	}
	t := time.AfterFunc(d, fn)
	return func() { t.Stop() }
}

// every chains one-shot timers rather than using a ticker so that a HostClock
// only needs AfterFunc, and so a slow fn delays the next tick instead of
// queueing ticks behind it.
func (rt *Runtime) every(d time.Duration, fn func()) (stop func()) {
	var (
		mu      sync.Mutex
		stopped bool
		cur     func()
	)
	var tick func()
	tick = func() {
		mu.Lock()
		if stopped {
			mu.Unlock()
			return
		}
		mu.Unlock()
		fn()
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			cur = rt.afterFunc(d, tick)
		}
	}
	mu.Lock()
	cur = rt.afterFunc(d, tick)
	mu.Unlock()
	return func() {
		mu.Lock()
		stopped = true
		s := cur
		mu.Unlock()
		s()
	}
}
