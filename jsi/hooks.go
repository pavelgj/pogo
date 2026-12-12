package jsi

import (
	"fmt"
	"sync"

	"github.com/pavelgj/pogo/ui"
)

// UseFunc returns a JS-callable Func with a stable identity for the component's
// lifetime. Each call runs the fn from the latest render, so it can read current state
// without being re-created; it is released on unmount. During SSR it returns an inert
// Func.
//
//	onPick := jsi.UseFunc(c, func(this jsi.Value, args []jsi.Value) any {
//		setPicked(args[0].String())
//		return nil
//	})
func UseFunc(c *ui.Ctx, fn func(this Value, args []Value) any) Func {
	latest := c.UseRef(fn)
	latest.Current = fn
	held := c.UseRef(Func{})
	c.UseEffect(func() func() {
		return func() {
			held.Current.Release()
			held.Current = Func{}
		}
	})
	if !available {
		return Func{}
	}
	if held.Current.release == nil {
		held.Current = newFunc(func(this Value, args []Value) any {
			return latest.Current(this, args)
		})
	}
	return held.Current
}

// UseScript loads a classic <script src> once per page and re-renders when it settles.
// Every component asking for the same src shares one tag; a script that already loaded
// reports loaded on the first render. A failed load is not cached, so a later mount
// retries. During SSR and native uitest it always reports (false, nil).
//
//	ready, err := jsi.UseScript(c, "/public/vendor/chart.js")
func UseScript(c *ui.Ctx, src string) (loaded bool, err error) {
	initial := scriptState{src: src}
	if available {
		initial = scripts.peek(src)
	}
	st, set := c.UseState(initial)
	c.UseEffect(func() func() {
		if !available {
			return nil // native uitest runs effects; stay unloaded so ready-gated code never touches JS
		}
		return scripts.load(src, set)
	}, src)
	if st.src != src {
		return false, nil // src changed; the effect for the new src has not reported yet
	}
	return st.loaded, st.err
}

type scriptState struct {
	src    string
	loaded bool
	err    error
}

type scriptEntry struct {
	state   scriptState
	waiters map[int]func(scriptState)
}

// scriptRegistry dedupes UseScript tags by src for the lifetime of the page.
type scriptRegistry struct {
	mu      sync.Mutex
	entries map[string]*scriptEntry
	nextID  int
}

var scripts = &scriptRegistry{entries: map[string]*scriptEntry{}}

func (r *scriptRegistry) peek(src string) scriptState {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entries[src]; e != nil {
		return e.state
	}
	return scriptState{src: src}
}

// load subscribes notify to src's outcome, injecting the tag on first use. The returned
// func unsubscribes (used as the effect cleanup).
func (r *scriptRegistry) load(src string, notify func(scriptState)) func() {
	r.mu.Lock()
	e := r.entries[src]
	if e == nil {
		e = &scriptEntry{state: scriptState{src: src}, waiters: map[int]func(scriptState){}}
		r.entries[src] = e
		r.mu.Unlock()
		r.inject(src, e)
		r.mu.Lock()
	}
	if e.state.loaded || e.state.err != nil {
		st := e.state
		r.mu.Unlock()
		notify(st)
		return nil
	}
	id := r.nextID
	r.nextID++
	e.waiters[id] = notify
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(e.waiters, id)
		r.mu.Unlock()
	}
}

func (r *scriptRegistry) inject(src string, e *scriptEntry) {
	doc := Global().Get("document")
	el := doc.Call("createElement", "script")
	var onLoad, onError Func
	settle := func(st scriptState) {
		onLoad.Release()
		onError.Release()
		r.mu.Lock()
		e.state = st
		if st.err != nil {
			delete(r.entries, src) // let a later mount retry
		}
		waiters := e.waiters
		e.waiters = nil
		r.mu.Unlock()
		if st.err != nil {
			el.Call("remove")
		}
		for _, w := range waiters {
			w(st)
		}
	}
	onLoad = NewFunc(func(Value, []Value) any {
		settle(scriptState{src: src, loaded: true})
		return nil
	})
	onError = NewFunc(func(Value, []Value) any {
		settle(scriptState{src: src, err: fmt.Errorf("jsi: failed to load script %q", src)})
		return nil
	})
	el.Call("addEventListener", "load", onLoad)
	el.Call("addEventListener", "error", onError)
	el.Set("src", src)
	doc.Get("head").Call("appendChild", el)
}
