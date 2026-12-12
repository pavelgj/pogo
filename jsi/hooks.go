package jsi

import (
	"fmt"
	"sync"

	"github.com/pavelgj/pogo/ui"
)

// UseFunc returns a JS-callable Func with a stable identity for the component's
// lifetime. Each call runs the fn from the latest render, so it can read current state
// without being re-created; it is released on unmount. During SSR it returns an inert
// Func. Panics if fn is nil.
//
//	onPick := jsi.UseFunc(c, func(this jsi.Value, args []jsi.Value) any {
//		setPicked(args[0].String())
//		return nil
//	})
//
// Known gap: the wrapper is created during render and released by an effect cleanup,
// so if a ui.ErrorBoundary discards the component during its first mount (before
// effects run), that one wrapper is never released.
func UseFunc(c *ui.Ctx, fn func(this Value, args []Value) any) Func {
	if fn == nil {
		panic("jsi: UseFunc called with a nil func")
	}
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
// retries. Empty, javascript:, vbscript: and data: URLs are refused with an error and
// no tag. Without a DOM (SSR, native uitest, WASM tests under Node) it always reports
// (false, nil).
//
//	ready, err := jsi.UseScript(c, "/public/vendor/chart.js")
//
// Pass ScriptOptions to pin a CDN script with Subresource Integrity:
//
//	ready, err := jsi.UseScript(c, "https://cdn.example/lib@1.2.3/lib.min.js",
//		jsi.ScriptOptions{Integrity: "sha384-..."})
func UseScript(c *ui.Ctx, src string, opts ...ScriptOptions) (loaded bool, err error) {
	if len(opts) > 1 {
		panic("jsi: UseScript takes at most one ScriptOptions")
	}
	var opt ScriptOptions
	if len(opts) == 1 {
		opt = opts[0]
	}
	urlErr := checkScriptURL(src)
	live := available && urlErr == nil && domAvailable()
	initial := scriptState{src: src}
	if live {
		initial = scripts.peek(src, opt)
	}
	st, set := c.UseState(initial)
	c.UseEffect(func() func() {
		if !live {
			return nil // no DOM to load into; stay unloaded so ready-gated code never touches JS
		}
		return scripts.load(src, opt, set)
	}, src)
	if urlErr != nil {
		return false, urlErr
	}
	if st.src != src {
		return false, nil // src changed; the effect for the new src has not reported yet
	}
	return st.loaded, st.err
}

// ScriptOptions are extra attributes for the <script> tag UseScript adds. Components
// share one tag per src, so the first caller's options shape the tag. A later caller
// that asks for an Integrity the shared tag wasn't loaded with gets an error instead
// of an unverified script; callers without Integrity accept whatever tag exists.
type ScriptOptions struct {
	// Integrity is a Subresource Integrity hash ("sha384-..."). The browser refuses to
	// run a script that doesn't match, and UseScript reports a load error.
	Integrity string
	// CrossOrigin sets the crossorigin attribute ("anonymous" or "use-credentials").
	// It defaults to "anonymous" when Integrity is set, since SRI on a cross-origin
	// script needs a CORS request.
	CrossOrigin string
}

type scriptState struct {
	src    string
	loaded bool
	err    error
}

type scriptEntry struct {
	state     scriptState
	integrity string // what the shared tag was created with
	waiters   map[int]func(scriptState)
}

// integrityErr reports a caller whose Integrity the shared tag can't vouch for.
func (e *scriptEntry) integrityErr(src string, opt ScriptOptions) error {
	if opt.Integrity == "" || opt.Integrity == e.integrity {
		return nil
	}
	if e.integrity == "" {
		return fmt.Errorf("jsi: script %q was already added without integrity, so %q can't be verified; pass the same ScriptOptions everywhere it's used", src, opt.Integrity)
	}
	return fmt.Errorf("jsi: script %q was already added with integrity %q, not %q", src, e.integrity, opt.Integrity)
}

// scriptRegistry dedupes UseScript tags by src for the lifetime of the page.
type scriptRegistry struct {
	mu      sync.Mutex
	entries map[string]*scriptEntry
	nextID  int
}

var scripts = &scriptRegistry{entries: map[string]*scriptEntry{}}

func (r *scriptRegistry) peek(src string, opt ScriptOptions) scriptState {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.entries[src]; e != nil {
		if err := e.integrityErr(src, opt); err != nil {
			return scriptState{src: src, err: err}
		}
		return e.state
	}
	return scriptState{src: src}
}

// load subscribes notify to src's outcome, injecting the tag on first use. The returned
// func unsubscribes (used as the effect cleanup).
func (r *scriptRegistry) load(src string, opt ScriptOptions, notify func(scriptState)) func() {
	r.mu.Lock()
	e := r.entries[src]
	if e == nil {
		e = &scriptEntry{state: scriptState{src: src}, integrity: opt.Integrity, waiters: map[int]func(scriptState){}}
		r.entries[src] = e
		r.mu.Unlock()
		r.inject(src, opt, e)
		r.mu.Lock()
	}
	if err := e.integrityErr(src, opt); err != nil {
		r.mu.Unlock()
		notify(scriptState{src: src, err: err})
		return nil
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

func (r *scriptRegistry) inject(src string, opt ScriptOptions, e *scriptEntry) {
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
		err := fmt.Errorf("jsi: failed to load script %q", src)
		if opt.Integrity != "" {
			err = fmt.Errorf("jsi: failed to load script %q (network error, integrity mismatch, or no CORS headers)", src)
		}
		settle(scriptState{src: src, err: err})
		return nil
	})
	el.Call("addEventListener", "load", onLoad)
	el.Call("addEventListener", "error", onError)
	crossOrigin := opt.CrossOrigin
	if opt.Integrity != "" {
		el.Set("integrity", opt.Integrity)
		if crossOrigin == "" {
			crossOrigin = "anonymous"
		}
	}
	if crossOrigin != "" {
		el.Set("crossOrigin", crossOrigin)
	}
	el.Set("src", src)
	doc.Get("head").Call("appendChild", el)
}
