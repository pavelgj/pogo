package ui

import (
	"fmt"
	"reflect"
)

// Ref holds a mutable value that persists across renders without triggering re-renders.
type Ref[T any] struct {
	Current T
}

// DOMRef holds a reference to a mounted DOM element (attached via ui.AttachRef).
type DOMRef struct {
	host Host
	node HostNode
}

// Node returns the underlying HostNode (js.Value in browser WASM), or nil if unmounted.
func (r *DOMRef) Node() HostNode {
	if r == nil {
		return nil
	}
	return r.node
}

// IsMounted reports whether this ref currently points to a live DOM element.
func (r *DOMRef) IsMounted() bool {
	return r != nil && r.node != nil
}

// Focus focuses the referenced DOM element if mounted.
func (r *DOMRef) Focus() {
	if r == nil || r.node == nil || r.host == nil {
		return
	}
	if a, ok := r.host.(HostActions); ok {
		a.Focus(r.node)
	}
}

// Blur removes focus from the referenced DOM element if mounted.
func (r *DOMRef) Blur() {
	if r == nil || r.node == nil || r.host == nil {
		return
	}
	if a, ok := r.host.(HostActions); ok {
		a.Blur(r.node)
	}
}

// ScrollIntoView scrolls the referenced DOM element into view if mounted.
func (r *DOMRef) ScrollIntoView() {
	if r == nil || r.node == nil || r.host == nil {
		return
	}
	if a, ok := r.host.(HostActions); ok {
		a.ScrollIntoView(r.node)
	}
}

func (r *DOMRef) layout() (HostLayout, bool) {
	if r == nil || r.node == nil || r.host == nil {
		return nil, false
	}
	l, ok := r.host.(HostLayout)
	return l, ok
}

// ScrollTop returns the element's vertical scroll offset, or 0 if unmounted.
func (r *DOMRef) ScrollTop() float64 {
	if l, ok := r.layout(); ok {
		return l.ScrollTop(r.node)
	}
	return 0
}

// SetScrollTop scrolls the element to top (clamped by the browser). Pair it
// with ScrollHeight to stick a log to the bottom:
//
//	c.UseEffect(func() func() { box.SetScrollTop(box.ScrollHeight()); return nil }, len(lines))
func (r *DOMRef) SetScrollTop(top float64) {
	if l, ok := r.layout(); ok {
		l.SetScrollTop(r.node, top)
	}
}

// ScrollHeight returns the height of the element's content including the
// part scrolled out of view, or 0 if unmounted.
func (r *DOMRef) ScrollHeight() float64 {
	if l, ok := r.layout(); ok {
		return l.ScrollHeight(r.node)
	}
	return 0
}

// ClientHeight returns the element's inner height (padding included, no
// borders or scrollbar), or 0 if unmounted.
func (r *DOMRef) ClientHeight() float64 {
	if l, ok := r.layout(); ok {
		return l.ClientHeight(r.node)
	}
	return 0
}

// ClientWidth returns the element's inner width (padding included, no
// borders or scrollbar), or 0 if unmounted.
func (r *DOMRef) ClientWidth() float64 {
	if l, ok := r.layout(); ok {
		return l.ClientWidth(r.node)
	}
	return 0
}

// ShowModal opens the referenced <dialog> as a modal: the browser traps
// focus inside it, renders ::backdrop, closes it on Escape and restores focus
// on close. Drive it from state and listen for "close" so Escape updates the
// state too:
//
//	c.UseEffect(func() func() {
//		if open {
//			dlg.ShowModal()
//		} else {
//			dlg.Close()
//		}
//		return nil
//	}, open)
//	return ui.Dialog(ui.AttachRef(dlg), ui.On("close", func(ui.Event) { setOpen(false) }), ...)
//
// It does nothing if the dialog is already open.
func (r *DOMRef) ShowModal() {
	if r == nil || r.node == nil || r.host == nil {
		return
	}
	if d, ok := r.host.(HostDialog); ok {
		d.ShowModal(r.node)
	}
}

// Close closes the referenced <dialog> and fires its "close" event. It does
// nothing if the dialog is not open.
func (r *DOMRef) Close() {
	if r == nil || r.node == nil || r.host == nil {
		return
	}
	if d, ok := r.host.(HostDialog); ok {
		d.Close(r.node)
	}
}

// Ctx is passed to every component render function and provides hooks as methods.
type Ctx struct {
	rt     *Runtime
	fiber  *fiber
	cursor int
	ssr    bool
	// done is set once the render function returns. Slot-based hooks called
	// afterwards (cleanups, handlers, goroutines) would read the wrong slot.
	done      bool
	ctxValues map[uint64]any
}

type stateSlot[T any] struct {
	value T
}

type memoSlot[T any] struct {
	value T
	deps  []any
}

type effectSlot struct {
	fn      func() func()
	cleanup func()
	deps    []any
	hasRun  bool
	always  bool
}

const errHookAfterRender = "ui: hook called after the component's render returned (in an effect, cleanup, event handler or goroutine). " +
	"Hooks must run during render: read what you need there (or keep it in a Ref) and use that value instead"

func (c *Ctx) nextSlot(init func() any) any {
	if c.done {
		panic(errHookAfterRender)
	}
	idx := c.cursor
	c.cursor++
	if idx < len(c.fiber.hooks) {
		return c.fiber.hooks[idx]
	}
	slot := init()
	c.fiber.hooks = append(c.fiber.hooks, slot)
	return slot
}

// UseState declares a stateful value scoped to this component instance.
// Calling the returned setter updates the value and schedules a re-render.
func (c *Ctx) UseState[T any](initial T) (T, func(T)) {
	if c.ssr {
		return initial, func(T) {}
	}
	raw := c.nextSlot(func() any { return &stateSlot[T]{value: initial} })
	slot, ok := raw.(*stateSlot[T])
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *stateSlot[%T], got %T)", c.cursor-1, initial, raw))
	}

	rt := c.rt
	f := c.fiber

	rt.mu.Lock()
	cur := slot.value
	rt.mu.Unlock()

	setter := func(next T) {
		rt.mu.Lock()
		if f.unmounted {
			rt.mu.Unlock()
			return
		}
		if valuesEqual(slot.value, next) {
			rt.mu.Unlock()
			return
		}
		slot.value = next
		rt.mu.Unlock()
		rt.markDirty(f)
	}
	return cur, setter
}

// UseStateFunc declares a stateful value whose updater receives the latest state.
// Prefer this over UseState when updating state from async goroutines (e.g. RPC callbacks)
// to avoid capturing stale state in closures.
func (c *Ctx) UseStateFunc[T any](initial T) (T, func(func(T) T)) {
	if c.ssr {
		return initial, func(func(T) T) {}
	}
	raw := c.nextSlot(func() any { return &stateSlot[T]{value: initial} })
	slot, ok := raw.(*stateSlot[T])
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *stateSlot[%T], got %T)", c.cursor-1, initial, raw))
	}

	rt := c.rt
	f := c.fiber

	rt.mu.Lock()
	cur := slot.value
	rt.mu.Unlock()

	updater := func(fn func(T) T) {
		rt.mu.Lock()
		if f.unmounted {
			rt.mu.Unlock()
			return
		}
		next := fn(slot.value)
		if valuesEqual(slot.value, next) {
			rt.mu.Unlock()
			return
		}
		slot.value = next
		rt.mu.Unlock()
		rt.markDirty(f)
	}
	return cur, updater
}

// UseMemo memoizes a computed value and only recomputes when one of deps changes.
func (c *Ctx) UseMemo[T any](compute func() T, deps ...any) T {
	if c.ssr {
		return compute()
	}
	raw := c.nextSlot(func() any {
		return &memoSlot[T]{
			value: compute(),
			deps:  cloneDeps(deps),
		}
	})
	slot, ok := raw.(*memoSlot[T])
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *memoSlot, got %T)", c.cursor-1, raw))
	}
	if !depsEqual(slot.deps, deps) {
		slot.value = compute()
		slot.deps = cloneDeps(deps)
	}
	return slot.value
}

// UseRef returns a stable mutable reference that persists across re-renders.
func (c *Ctx) UseRef[T any](initial T) *Ref[T] {
	if c.ssr {
		return &Ref[T]{Current: initial}
	}
	raw := c.nextSlot(func() any { return &Ref[T]{Current: initial} })
	ref, ok := raw.(*Ref[T])
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *Ref[%T], got %T)", c.cursor-1, initial, raw))
	}
	return ref
}

// UseDOMRef returns a stable DOMRef that can be bound to an element with ui.AttachRef.
func (c *Ctx) UseDOMRef() *DOMRef {
	if c.ssr {
		return &DOMRef{}
	}
	raw := c.nextSlot(func() any { return &DOMRef{} })
	ref, ok := raw.(*DOMRef)
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *DOMRef, got %T)", c.cursor-1, raw))
	}
	return ref
}

// UseEffect schedules a side effect to run after the DOM commit.
// When deps is empty, the effect runs once on mount and cleans up on unmount.
// When deps are provided, it re-runs whenever any dependency changes.
// Effects are skipped during SSR.
func (c *Ctx) UseEffect(fn func() func(), deps ...any) {
	if c.ssr {
		return
	}
	raw := c.nextSlot(func() any { return &effectSlot{} })
	slot, ok := raw.(*effectSlot)
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *effectSlot, got %T)", c.cursor-1, raw))
	}
	if !slot.hasRun || !depsEqual(slot.deps, deps) {
		slot.fn = fn
		slot.deps = cloneDeps(deps)
		slot.always = false
		c.rt.queueEffect(slot)
	}
}

// UseEffectAlways runs fn after every committed render (skipped during SSR).
func (c *Ctx) UseEffectAlways(fn func() func()) {
	if c.ssr {
		return
	}
	raw := c.nextSlot(func() any { return &effectSlot{always: true} })
	slot, ok := raw.(*effectSlot)
	if !ok {
		panic(fmt.Sprintf("ui: hook order mismatch at slot %d (expected *effectSlot, got %T)", c.cursor-1, raw))
	}
	slot.fn = fn
	slot.always = true
	c.rt.queueEffect(slot)
}

// UseHydrated reports whether the component may render browser-only values. It
// is false during SSR and the hydration render, so the client's first pass
// matches the server HTML, then an effect flips it and the component re-renders
// with true. Components first mounted on the client get true right away.
//
// Use it for output that differs between server and browser: local times
// (time.Local is the server's zone during SSR), localStorage, window size.
// Hydration would patch differing text, but the server HTML would show the
// wrong value until the WASM loads, and differing attributes log warnings.
//
//	ts := "--:--"
//	if c.UseHydrated() {
//		ts = time.UnixMilli(ms).Format("15:04") // browser-local
//	}
func (c *Ctx) UseHydrated() bool {
	if c.ssr {
		return false
	}
	hydrated, setHydrated := c.UseState(!c.rt.hydrating)
	c.UseEffect(func() func() {
		setHydrated(true) // no-op (no re-render) when already true
		return nil
	})
	return hydrated
}

// UseContext reads the nearest ancestor Context[T] value, or returns its default.
func (c *Ctx) UseContext[T any](ctx *Context[T]) T {
	// UseContext takes no slot, so check here: read later, it would silently
	// return the value from render time.
	if c.done {
		panic(errHookAfterRender)
	}
	if c.ctxValues != nil {
		if raw, ok := c.ctxValues[ctx.id]; ok {
			if typed, ok := raw.(T); ok {
				return typed
			}
		}
	}
	return ctx.defaultVal
}

func cloneDeps(deps []any) []any {
	if len(deps) == 0 {
		return nil
	}
	cp := make([]any, len(deps))
	copy(cp, deps)
	return cp
}

func depsEqual(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !valuesEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	if ta != tb {
		return false
	}
	// Type.Comparable is true for structs and arrays holding interfaces, yet ==
	// panics when those hold a slice, map or func; Value.Comparable checks the
	// dynamic contents.
	if ta.Comparable() && reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() {
		return a == b
	}
	// The same slice passed again (same backing array and length) is equal
	// without walking it, so memoizing on a large slice that only changes
	// by reassignment stays O(1) per render.
	if ta.Kind() == reflect.Slice {
		va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
		if va.Len() == vb.Len() && va.Pointer() == vb.Pointer() {
			return true
		}
	}
	return reflect.DeepEqual(a, b)
}
