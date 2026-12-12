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

func (c *Ctx) nextSlot(init func() any) any {
	if c.done {
		panic("ui: hook called after the component's render returned (in an effect, cleanup, event handler or goroutine). " +
			"Hooks must run during render: read what you need there (or keep it in a Ref) and use that value instead")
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

// UseContext reads the nearest ancestor Context[T] value, or returns its default.
func (c *Ctx) UseContext[T any](ctx *Context[T]) T {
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
	if ta.Comparable() {
		return a == b
	}
	return reflect.DeepEqual(a, b)
}
