package uitest

import (
	"sort"
	"sync"
	"time"
)

// Clock is a fake clock for ui.UseInterval, ui.UseTimeout and anything built
// on them (rpc.UseQuery polling). Timers only fire inside Advance, so tests
// are deterministic and never sleep:
//
//	clock := uitest.NewClock()
//	s := uitest.Mount(root, uitest.WithClock(clock))
//	s.ByTestID("search").Input("sleepy")
//	clock.Advance(250 * time.Millisecond) // the debounce fires and the screen re-renders
type Clock struct {
	mu      sync.Mutex
	elapsed time.Duration
	seq     int
	timers  []*fakeTimer
}

type fakeTimer struct {
	due time.Duration
	seq int // FIFO among timers due at the same instant
	fn  func()
}

// NewClock returns a fake clock with no pending timers.
func NewClock() *Clock { return &Clock{} }

// Advance moves the clock forward by d, firing every timer that comes due in
// order, including timers scheduled by those callbacks (an interval of 1s
// fires 3 times in Advance(3*time.Second)). Each callback runs synchronously
// and its re-renders are flushed before Advance moves on.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.elapsed + d
	c.mu.Unlock()
	for {
		c.mu.Lock()
		if len(c.timers) == 0 || c.timers[0].due > target {
			c.elapsed = target
			c.mu.Unlock()
			return
		}
		t := c.timers[0]
		c.timers = c.timers[1:]
		c.elapsed = t.due
		c.mu.Unlock()
		t.fn() // without the lock: callbacks schedule and stop timers
	}
}

// Pending reports how many timers are scheduled, e.g. to check that an
// unmounted component stopped its interval.
func (c *Clock) Pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

func (c *Clock) afterFunc(d time.Duration, fn func()) (stop func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{due: c.elapsed + max(d, 0), seq: c.seq, fn: fn}
	c.seq++
	c.timers = append(c.timers, t)
	sort.Slice(c.timers, func(i, j int) bool {
		a, b := c.timers[i], c.timers[j]
		return a.due < b.due || (a.due == b.due && a.seq < b.seq)
	})
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for i, x := range c.timers {
			if x == t {
				c.timers = append(c.timers[:i], c.timers[i+1:]...)
				return
			}
		}
	}
}

// Option configures Mount, Hydrate and HydrateHTML.
type Option func(*memHost)

// WithClock drives the screen's timers from clock instead of real time.
func WithClock(clock *Clock) Option {
	return func(h *memHost) { h.clock = clock }
}

// WithAppleKeyboard makes "mod" in UseHotkey combos mean Meta (Cmd) instead
// of the default Ctrl.
func WithAppleKeyboard() Option {
	return func(h *memHost) { h.appleKeyboard = true }
}
