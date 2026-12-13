package ui

import (
	"maps"
	"strings"
	"sync"
)

// Runtime owns a mounted (or hydrated) component tree and manages state updates,
// VDOM diffing, DOM patching, and effect lifecycles.
type Runtime struct {
	host      Host
	container HostNode
	root      *fiber

	mu             sync.Mutex
	dirty          map[*fiber]struct{}
	flushScheduled bool
	flushing       bool
	pendingEffects []*effectSlot
	// pendingFocus is the first client-mounted element with autofocus in the
	// current commit. Browsers ignore the attribute on inserted nodes, so it
	// is focused once the commit is attached to the document.
	pendingFocus HostNode
	// hydrating is true while Hydrate renders the initial tree, so UseHydrated
	// can match the server's output on that first pass.
	hydrating bool
}

// eventSlot holds a mutable Go callback behind a single stable Host listener so
// re-renders swap the Go function pointer without touching the DOM bridge.
type eventSlot struct {
	name    string
	fn      func(Event)
	cleanup func()
}

type fiber struct {
	node       Node
	parent     *fiber
	parentHost HostNode
	hostNode   HostNode
	children   []*fiber
	child      *fiber
	hooks      []any
	ctxValues  map[uint64]any
	eventSlots []*eventSlot
	domRef     *DOMRef
	caughtErr  any
	unmounted  bool // guarded by Runtime.mu
}

type hydrateCursor struct {
	parent  HostNode
	current HostNode
}

// Mount renders root into container from scratch (clearing any existing children).
func Mount(host Host, container HostNode, root Node) *Runtime {
	for ch := host.FirstChild(container); ch != nil; {
		next := host.NextSibling(ch)
		host.RemoveChild(container, ch)
		ch = next
	}

	rt := &Runtime{
		host:      host,
		container: container,
		dirty:     make(map[*fiber]struct{}),
	}
	rt.root = rt.mountFiber(root, nil, container, nil, nil)
	rt.runPendingEffects()
	return rt
}

// Hydrate adopts existing SSR DOM nodes inside container, attaches event listeners,
// and gracefully patches any mismatches without tearing down matching DOM.
func Hydrate(host Host, container HostNode, root Node) *Runtime {
	rt := &Runtime{
		host:      host,
		container: container,
		dirty:     make(map[*fiber]struct{}),
	}
	cursor := &hydrateCursor{
		parent:  container,
		current: host.FirstChild(container),
	}
	rt.hydrating = true
	rt.root = rt.hydrateFiber(root, nil, container, nil, cursor)
	rt.hydrating = false
	for cursor.current != nil {
		next := host.NextSibling(cursor.current)
		host.RemoveChild(container, cursor.current)
		cursor.current = next
	}
	rt.runPendingEffects()
	return rt
}

// Update reconciles the mounted tree against a new root Node (e.g. on route change).
func (rt *Runtime) Update(root Node) {
	rt.root = rt.reconcileFiber(rt.root, root, nil, rt.container, nil, nil)
	rt.runPendingEffects()
}

// Unmount cleans up all effects, removes event listeners, and detaches DOM nodes.
func (rt *Runtime) Unmount() {
	if rt.root != nil {
		rt.unmountFiber(rt.root)
		rt.root = nil
	}
}

func (rt *Runtime) markDirty(f *fiber) {
	rt.mu.Lock()
	if f.unmounted {
		rt.mu.Unlock()
		return
	}
	rt.dirty[f] = struct{}{}
	shouldSchedule := !rt.flushScheduled && !rt.flushing
	if shouldSchedule {
		rt.flushScheduled = true
	}
	rt.mu.Unlock()

	if shouldSchedule {
		rt.host.ScheduleFlush(rt.Flush)
	}
}

// Flush synchronously processes all dirty component re-renders and queued effects.
func (rt *Runtime) Flush() {
	rt.mu.Lock()
	if rt.flushing {
		rt.mu.Unlock()
		return
	}
	rt.flushing = true
	rt.flushScheduled = false
	rt.mu.Unlock()

	defer func() {
		rt.mu.Lock()
		rt.flushing = false
		hasMore := len(rt.dirty) > 0 && !rt.flushScheduled
		if hasMore {
			rt.flushScheduled = true
		}
		rt.mu.Unlock()
		if hasMore {
			rt.host.ScheduleFlush(rt.Flush)
		}
	}()

	for pass := 0; pass < 32; pass++ {
		rt.mu.Lock()
		if len(rt.dirty) == 0 {
			rt.mu.Unlock()
			break
		}
		batch := make([]*fiber, 0, len(rt.dirty))
		for f := range rt.dirty {
			batch = append(batch, f)
		}
		clear(rt.dirty)
		rt.mu.Unlock()

		for _, f := range batch {
			if rt.isUnmounted(f) || f.node.kind != KindComponent {
				continue
			}
			rt.rerenderComponent(f)
		}
		rt.runPendingEffects()
	}
}

func (rt *Runtime) queueEffect(slot *effectSlot) {
	rt.pendingEffects = append(rt.pendingEffects, slot)
}

func (rt *Runtime) runPendingEffects() {
	if rt.pendingFocus != nil {
		if a, ok := rt.host.(HostActions); ok {
			a.Focus(rt.pendingFocus)
		}
		rt.pendingFocus = nil
	}
	for len(rt.pendingEffects) > 0 {
		effects := rt.pendingEffects
		rt.pendingEffects = nil
		for _, slot := range effects {
			if slot.cleanup != nil {
				slot.cleanup()
				slot.cleanup = nil
			}
			slot.hasRun = true
			if slot.fn != nil {
				slot.cleanup = slot.fn()
			}
		}
	}
}

func (rt *Runtime) rerenderComponent(f *fiber) {
	var caught any
	func() {
		defer func() {
			if r := recover(); r != nil {
				caught = r
			}
		}()
		ctx := &Ctx{
			rt:        rt,
			fiber:     f,
			ctxValues: f.ctxValues,
		}
		nextNode := f.node.comp.render(ctx)
		ctx.done = true
		anchor := nextHostAnchor(f)
		f.child = rt.reconcileFiber(f.child, nextNode, f, f.parentHost, f.ctxValues, anchor)
	}()
	if caught != nil {
		if boundary := findErrorBoundary(f); boundary != nil {
			rt.tripBoundary(boundary, caught)
			return
		}
		panic(caught)
	}
}

func findErrorBoundary(f *fiber) *fiber {
	for cur := f.parent; cur != nil; cur = cur.parent {
		if cur.node.kind == KindErrorBoundary {
			return cur
		}
	}
	return nil
}

func (rt *Runtime) tripBoundary(b *fiber, err any) {
	b.caughtErr = err
	for _, ch := range b.children {
		rt.unmountFiber(ch)
	}
	b.children = nil
	if b.node.boundary.fallback != nil {
		anchor := nextHostAnchor(b)
		fb := b.node.boundary.fallback(err)
		b.children = []*fiber{rt.mountFiber(fb, b, b.parentHost, b.ctxValues, anchor)}
	}
}

func (rt *Runtime) mountFiber(n Node, parent *fiber, parentHost HostNode, ctxValues map[uint64]any, anchor HostNode) *fiber {
	f := &fiber{
		node:       n,
		parent:     parent,
		parentHost: parentHost,
		ctxValues:  ctxValues,
	}

	switch n.kind {
	case KindEmpty:
		return f

	case KindText:
		f.hostNode = rt.host.CreateText(n.text)
		rt.host.InsertBefore(parentHost, f.hostNode, anchor)
		return f

	case KindElement:
		el := n.el
		ns := el.ns
		if ns == "" && parent != nil && parent.node.kind == KindElement && parent.node.el.ns == SVGNamespace && !strings.EqualFold(parent.node.el.tag, "foreignObject") {
			ns = SVGNamespace
		}
		var dom HostNode
		if ns != "" {
			dom = rt.host.CreateElementNS(ns, el.tag)
		} else {
			dom = rt.host.CreateElement(el.tag)
		}
		f.hostNode = dom
		for _, a := range el.attrs {
			if !skipValueAttr(el, a.name) {
				rt.host.SetAttr(dom, a.name, a.value)
			}
		}
		rt.attachEvents(f, el.events)
		rt.bindRef(f, el.domRef)
		if rt.pendingFocus == nil {
			if _, ok := el.getAttr("autofocus"); ok {
				rt.pendingFocus = dom
			}
		}
		if !el.hasRaw && len(el.children) > 0 {
			f.children = make([]*fiber, len(el.children))
			for i, ch := range el.children {
				f.children[i] = rt.mountFiber(ch, f, dom, ctxValues, nil)
			}
		}
		rt.setProps(dom, el, false)
		rt.host.InsertBefore(parentHost, dom, anchor)
		return f

	case KindFragment:
		if len(n.children) > 0 {
			f.children = make([]*fiber, len(n.children))
			for i, ch := range n.children {
				f.children[i] = rt.mountFiber(ch, f, parentHost, ctxValues, anchor)
			}
		}
		return f

	case KindContextProvider:
		childCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		f.ctxValues = childCtx
		if len(n.provider.children) > 0 {
			f.children = make([]*fiber, len(n.provider.children))
			for i, ch := range n.provider.children {
				f.children[i] = rt.mountFiber(ch, f, parentHost, childCtx, anchor)
			}
		}
		return f

	case KindErrorBoundary:
		var caught any
		func() {
			defer func() {
				if r := recover(); r != nil {
					caught = r
				}
			}()
			if len(n.boundary.children) > 0 {
				f.children = make([]*fiber, 0, len(n.boundary.children))
				for _, ch := range n.boundary.children {
					f.children = append(f.children, rt.mountFiber(ch, f, parentHost, ctxValues, anchor))
				}
			}
		}()
		if caught != nil {
			rt.tripBoundary(f, caught)
		}
		return f

	case KindComponent:
		ctx := &Ctx{
			rt:        rt,
			fiber:     f,
			ctxValues: ctxValues,
		}
		rendered := n.comp.render(ctx)
		ctx.done = true
		f.child = rt.mountFiber(rendered, f, parentHost, ctxValues, anchor)
		return f
	}
	return f
}

func (rt *Runtime) hydrateFiber(n Node, parent *fiber, parentHost HostNode, ctxValues map[uint64]any, cursor *hydrateCursor) *fiber {
	f := &fiber{
		node:       n,
		parent:     parent,
		parentHost: parentHost,
		ctxValues:  ctxValues,
	}

	switch n.kind {
	case KindEmpty:
		return f

	case KindText:
		if cursor.current != nil && rt.host.NodeTag(cursor.current) == "" {
			f.hostNode = cursor.current
			cursor.current = rt.host.NextSibling(cursor.current)
			rt.host.SetText(f.hostNode, n.text)
			return f
		}
		f.hostNode = rt.host.CreateText(n.text)
		rt.host.InsertBefore(parentHost, f.hostNode, cursor.current)
		return f

	case KindElement:
		el := n.el
		// NodeTag is lowercase while SVG builders keep camelCase (linearGradient).
		if cursor.current != nil && strings.EqualFold(rt.host.NodeTag(cursor.current), el.tag) {
			dom := cursor.current
			cursor.current = rt.host.NextSibling(cursor.current)
			f.hostNode = dom
			rt.hydrateAttrs(f, dom, el)
			rt.attachEvents(f, el.events)
			rt.bindRef(f, el.domRef)

			if el.hasRaw {
				rt.setProps(dom, el, true) // SSR already populated innerHTML
				return f
			}

			childCursor := &hydrateCursor{
				parent:  dom,
				current: rt.host.FirstChild(dom),
			}
			if len(el.children) > 0 {
				f.children = make([]*fiber, len(el.children))
				for i, ch := range el.children {
					f.children[i] = rt.hydrateFiber(ch, f, dom, ctxValues, childCursor)
				}
			}
			for childCursor.current != nil {
				next := rt.host.NextSibling(childCursor.current)
				rt.host.RemoveChild(dom, childCursor.current)
				childCursor.current = next
			}
			rt.setProps(dom, el, false)
			return f
		}
		return rt.mountFiber(n, parent, parentHost, ctxValues, cursor.current)

	case KindFragment:
		if len(n.children) > 0 {
			f.children = make([]*fiber, len(n.children))
			for i, ch := range n.children {
				f.children[i] = rt.hydrateFiber(ch, f, parentHost, ctxValues, cursor)
			}
		}
		return f

	case KindContextProvider:
		childCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		f.ctxValues = childCtx
		if len(n.provider.children) > 0 {
			f.children = make([]*fiber, len(n.provider.children))
			for i, ch := range n.provider.children {
				f.children[i] = rt.hydrateFiber(ch, f, parentHost, childCtx, cursor)
			}
		}
		return f

	case KindErrorBoundary:
		var caught any
		func() {
			defer func() {
				if r := recover(); r != nil {
					caught = r
				}
			}()
			if len(n.boundary.children) > 0 {
				f.children = make([]*fiber, 0, len(n.boundary.children))
				for _, ch := range n.boundary.children {
					f.children = append(f.children, rt.hydrateFiber(ch, f, parentHost, ctxValues, cursor))
				}
			}
		}()
		if caught != nil {
			rt.tripBoundary(f, caught)
		}
		return f

	case KindComponent:
		ctx := &Ctx{
			rt:        rt,
			fiber:     f,
			ctxValues: ctxValues,
		}
		rendered := n.comp.render(ctx)
		ctx.done = true
		f.child = rt.hydrateFiber(rendered, f, parentHost, ctxValues, cursor)
		return f
	}
	return f
}

func (rt *Runtime) reconcileFiber(old *fiber, next Node, parent *fiber, parentHost HostNode, ctxValues map[uint64]any, anchor HostNode) *fiber {
	if old == nil {
		return rt.mountFiber(next, parent, parentHost, ctxValues, anchor)
	}
	if !sameNodeType(old.node, next) {
		insertAnchor := old.firstHostNode()
		if insertAnchor == nil {
			insertAnchor = anchor
		}
		mounted := rt.mountFiber(next, parent, parentHost, ctxValues, insertAnchor)
		rt.unmountFiber(old)
		return mounted
	}

	old.parent = parent
	old.parentHost = parentHost

	switch next.kind {
	case KindEmpty:
		old.node = next
		old.ctxValues = ctxValues
		return old

	case KindText:
		if old.node.text != next.text {
			rt.host.SetText(old.hostNode, next.text)
		}
		old.node = next
		old.ctxValues = ctxValues
		return old

	case KindElement:
		rt.patchElement(old, next.el)
		old.node = next
		old.ctxValues = ctxValues
		if !next.el.hasRaw {
			old.children = rt.reconcileChildren(old.children, next.el.children, old, old.hostNode, ctxValues, nil)
		}
		// Always sync controlled DOM props (the user may have edited an <input> live).
		rt.setProps(old.hostNode, next.el, false)
		return old

	case KindFragment:
		old.node = next
		old.ctxValues = ctxValues
		old.children = rt.reconcileChildren(old.children, next.children, old, parentHost, ctxValues, anchor)
		return old

	case KindContextProvider:
		childCtx := deriveCtxValues(ctxValues, next.provider.id, next.provider.value)
		old.node = next
		old.ctxValues = childCtx
		old.children = rt.reconcileChildren(old.children, next.provider.children, old, parentHost, childCtx, anchor)
		return old

	case KindErrorBoundary:
		old.node = next
		old.ctxValues = ctxValues
		old.caughtErr = nil
		var caught any
		func() {
			defer func() {
				if r := recover(); r != nil {
					caught = r
				}
			}()
			old.children = rt.reconcileChildren(old.children, next.boundary.children, old, parentHost, ctxValues, anchor)
		}()
		if caught != nil {
			rt.tripBoundary(old, caught)
		}
		return old

	case KindComponent:
		old.node = next
		old.ctxValues = ctxValues
		ctx := &Ctx{
			rt:        rt,
			fiber:     old,
			ctxValues: ctxValues,
		}
		rendered := next.comp.render(ctx)
		ctx.done = true
		old.child = rt.reconcileFiber(old.child, rendered, old, parentHost, ctxValues, anchor)
		return old
	}
	return old
}

func (rt *Runtime) reconcileChildren(oldList []*fiber, nextList []Node, parent *fiber, parentHost HostNode, ctxValues map[uint64]any, afterAnchor HostNode) []*fiber {
	// Fast path: mounting into an empty list appends in exact order with zero DOM moves.
	if len(oldList) == 0 {
		if len(nextList) == 0 {
			return nil
		}
		nextFibers := make([]*fiber, len(nextList))
		for i, n := range nextList {
			nextFibers[i] = rt.mountFiber(n, parent, parentHost, ctxValues, afterAnchor)
		}
		return nextFibers
	}

	// Fast path: clearing all children.
	if len(nextList) == 0 {
		for _, f := range oldList {
			rt.unmountFiber(f)
		}
		return nil
	}

	// Index old keyed fibers for O(1) lookup.
	var oldKeyed map[string]int
	for i, f := range oldList {
		if k := f.node.KeyValue(); k != "" {
			if oldKeyed == nil {
				oldKeyed = make(map[string]int, len(oldList))
			}
			oldKeyed[k] = i
		}
	}

	used := make([]bool, len(oldList))
	nextFibers := make([]*fiber, len(nextList))
	oldIdx := make([]int, len(nextList))

	lastOldIdx := -1
	needReorder := false

	for i, n := range nextList {
		matchedIdx := -1
		if k := n.KeyValue(); k != "" {
			if idx, ok := oldKeyed[k]; ok && !used[idx] && sameNodeType(oldList[idx].node, n) {
				matchedIdx = idx
			}
		} else if i < len(oldList) && oldList[i].node.KeyValue() == "" && !used[i] && sameNodeType(oldList[i].node, n) {
			matchedIdx = i
		}

		if matchedIdx >= 0 {
			used[matchedIdx] = true
			matched := oldList[matchedIdx]
			if matchedIdx < lastOldIdx {
				needReorder = true
			} else {
				lastOldIdx = matchedIdx
			}

			var prevFirst HostNode
			needsHostCheck := matched.node.kind == KindComponent || matched.node.kind == KindFragment || matched.node.kind == KindContextProvider
			if needsHostCheck {
				prevFirst = matched.firstHostNode()
			}

			reconciled := rt.reconcileFiber(matched, n, parent, parentHost, ctxValues, afterAnchor)
			nextFibers[i] = reconciled

			// If a component or fragment newly materialized host nodes, ensure placement.
			if needsHostCheck && prevFirst == nil && reconciled.firstHostNode() != nil {
				oldIdx[i] = -1
				needReorder = true
			} else {
				oldIdx[i] = matchedIdx
			}
		} else {
			nextFibers[i] = rt.mountFiber(n, parent, parentHost, ctxValues, afterAnchor)
			oldIdx[i] = -1
			// Newly mounted nodes were appended at afterAnchor; reorder only if any
			// reused node ends up after this index (checked below).
			needReorder = true
		}
	}

	// Unmount any old fibers that were not reused.
	for i, f := range oldList {
		if !used[i] {
			rt.unmountFiber(f)
		}
	}

	if !needReorder {
		return nextFibers
	}

	// Use Longest Increasing Subsequence (LIS) over oldIdx so stationary DOM nodes
	// are untouched and only moved/inserted nodes trigger InsertBefore (zero NextSibling calls).
	inLIS := computeLIS(oldIdx)
	nextAnchor := afterAnchor
	for i := len(nextFibers) - 1; i >= 0; i-- {
		f := nextFibers[i]
		if !inLIS[i] {
			rt.moveFiberBefore(f, parentHost, nextAnchor)
		}
		if first := f.firstHostNode(); first != nil {
			nextAnchor = first
		}
	}

	return nextFibers
}

// computeLIS returns a mask marking indices in oldIdx (ignoring -1 entries) that form
// a longest strictly increasing subsequence. Runs in O(n log n) in pure Go.
func computeLIS(oldIdx []int) []bool {
	n := len(oldIdx)
	inLIS := make([]bool, n)
	tails := make([]int, 0, n) // indices into oldIdx of smallest tail for each length
	prev := make([]int, n)

	for i, v := range oldIdx {
		if v < 0 {
			prev[i] = -1
			continue
		}
		// Binary search for first tail with oldIdx[tail] >= v.
		lo, hi := 0, len(tails)
		for lo < hi {
			mid := (lo + hi) >> 1
			if oldIdx[tails[mid]] < v {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo > 0 {
			prev[i] = tails[lo-1]
		} else {
			prev[i] = -1
		}
		if lo == len(tails) {
			tails = append(tails, i)
		} else {
			tails[lo] = i
		}
	}

	if len(tails) == 0 {
		return inLIS
	}
	for k := tails[len(tails)-1]; k >= 0; k = prev[k] {
		inLIS[k] = true
	}
	return inLIS
}

func (rt *Runtime) moveFiberBefore(f *fiber, parentHost HostNode, anchor HostNode) {
	switch f.node.kind {
	case KindEmpty:
		return
	case KindText, KindElement:
		if f.hostNode != nil {
			rt.host.InsertBefore(parentHost, f.hostNode, anchor)
		}
	case KindFragment, KindContextProvider, KindErrorBoundary:
		curAnchor := anchor
		for i := len(f.children) - 1; i >= 0; i-- {
			rt.moveFiberBefore(f.children[i], parentHost, curAnchor)
			if first := f.children[i].firstHostNode(); first != nil {
				curAnchor = first
			}
		}
	case KindComponent:
		if f.child != nil {
			rt.moveFiberBefore(f.child, parentHost, anchor)
		}
	}
}

func (rt *Runtime) patchElement(f *fiber, next *Element) {
	old := f.node.el
	dom := f.hostNode

	// Remove deleted attributes.
	for _, oa := range old.attrs {
		if _, ok := next.getAttr(oa.name); !ok {
			rt.host.RemoveAttr(dom, oa.name)
		}
	}
	// Set added or changed attributes.
	for _, na := range next.attrs {
		if skipValueAttr(next, na.name) {
			continue
		}
		if ov, ok := old.getAttr(na.name); !ok || ov != na.value {
			rt.host.SetAttr(dom, na.name, na.value)
		}
	}

	// Update event handlers in place without tearing down host listeners.
	rt.patchEvents(f, next.events)
	rt.bindRef(f, next.domRef)
}

// setProps syncs el's live DOM properties. Callers run it after the children are
// in place: a <select>'s value only sticks once the matching <option> exists.
func (rt *Runtime) setProps(dom HostNode, el *Element, skipInnerHTML bool) {
	for _, p := range el.props {
		if skipInnerHTML && p.name == "innerHTML" {
			continue
		}
		rt.host.SetProp(dom, p.name, p.value)
	}
}

// skipValueAttr reports whether attribute name is ui.Value on a <select> or
// <textarea>. HTML has no such attribute (SSR renders a selected <option> or the
// text content), so only the DOM property is set, as after hydration.
func skipValueAttr(el *Element, name string) bool {
	return name == "value" && (el.tag == "select" || el.tag == "textarea")
}

func (rt *Runtime) bindRef(f *fiber, next *DOMRef) {
	if f.domRef == next {
		if next != nil {
			next.host = rt.host
			next.node = f.hostNode
		}
		return
	}
	if f.domRef != nil && rt.host.SameNode(f.domRef.node, f.hostNode) {
		f.domRef.node = nil
	}
	f.domRef = next
	if next != nil {
		next.host = rt.host
		next.node = f.hostNode
	}
}

func (rt *Runtime) clearRef(f *fiber) {
	if f.domRef != nil && rt.host.SameNode(f.domRef.node, f.hostNode) {
		f.domRef.node = nil
	}
	f.domRef = nil
}

func (rt *Runtime) attachEvents(f *fiber, events []eventKV) {
	if len(events) == 0 {
		return
	}
	f.eventSlots = make([]*eventSlot, len(events))
	for i, ev := range events {
		slot := &eventSlot{name: ev.name, fn: ev.fn}
		slot.cleanup = rt.host.AddEventListener(f.hostNode, ev.name, func(e Event) {
			if slot.fn != nil {
				slot.fn(e)
			}
		})
		f.eventSlots[i] = slot
	}
}

func (rt *Runtime) patchEvents(f *fiber, next []eventKV) {
	if len(f.eventSlots) == 0 && len(next) == 0 {
		return
	}
	// Remove slots whose event name is no longer present.
	if len(f.eventSlots) > 0 {
		kept := f.eventSlots[:0]
		for _, slot := range f.eventSlots {
			found := false
			for _, ev := range next {
				if ev.name == slot.name {
					found = true
					break
				}
			}
			if found {
				kept = append(kept, slot)
			} else if slot.cleanup != nil {
				slot.cleanup()
			}
		}
		f.eventSlots = kept
	}
	// Update existing slots in place (zero Host calls!) or attach brand-new events.
	for _, ev := range next {
		updated := false
		for _, slot := range f.eventSlots {
			if slot.name == ev.name {
				slot.fn = ev.fn
				updated = true
				break
			}
		}
		if !updated {
			slot := &eventSlot{name: ev.name, fn: ev.fn}
			slot.cleanup = rt.host.AddEventListener(f.hostNode, ev.name, func(e Event) {
				if slot.fn != nil {
					slot.fn(e)
				}
			})
			f.eventSlots = append(f.eventSlots, slot)
		}
	}
}

func (rt *Runtime) detachEvents(f *fiber) {
	for _, slot := range f.eventSlots {
		if slot.cleanup != nil {
			slot.cleanup()
		}
	}
	f.eventSlots = nil
}

// markUnmounted flags f as unmounted, reporting false if it already was. State
// setters check the flag under rt.mu from other goroutines (timers, RPCs).
func (rt *Runtime) markUnmounted(f *fiber) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if f.unmounted {
		return false
	}
	f.unmounted = true
	return true
}

func (rt *Runtime) isUnmounted(f *fiber) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return f.unmounted
}

func (rt *Runtime) unmountFiber(f *fiber) {
	if f == nil || !rt.markUnmounted(f) {
		return
	}

	for _, raw := range f.hooks {
		if slot, ok := raw.(*effectSlot); ok && slot.cleanup != nil {
			slot.cleanup()
			slot.cleanup = nil
		}
	}

	switch f.node.kind {
	case KindText:
		if f.hostNode != nil {
			rt.host.RemoveChild(f.parentHost, f.hostNode)
		}
	case KindElement:
		rt.clearRef(f)
		rt.detachEvents(f)
		for _, ch := range f.children {
			rt.unmountSubtreeHooks(ch)
		}
		if f.hostNode != nil {
			rt.host.RemoveChild(f.parentHost, f.hostNode)
		}
	case KindFragment, KindContextProvider, KindErrorBoundary:
		for _, ch := range f.children {
			rt.unmountFiber(ch)
		}
	case KindComponent:
		if f.child != nil {
			rt.unmountFiber(f.child)
		}
	}
}

func (rt *Runtime) unmountSubtreeHooks(f *fiber) {
	if f == nil || !rt.markUnmounted(f) {
		return
	}
	for _, raw := range f.hooks {
		if slot, ok := raw.(*effectSlot); ok && slot.cleanup != nil {
			slot.cleanup()
			slot.cleanup = nil
		}
	}
	rt.clearRef(f)
	rt.detachEvents(f)
	for _, ch := range f.children {
		rt.unmountSubtreeHooks(ch)
	}
	if f.child != nil {
		rt.unmountSubtreeHooks(f.child)
	}
}

func (f *fiber) firstHostNode() HostNode {
	if f == nil {
		return nil
	}
	switch f.node.kind {
	case KindText, KindElement:
		return f.hostNode
	case KindFragment, KindContextProvider, KindErrorBoundary:
		for _, ch := range f.children {
			if n := ch.firstHostNode(); n != nil {
				return n
			}
		}
	case KindComponent:
		return f.child.firstHostNode()
	}
	return nil
}

func nextHostAnchor(f *fiber) HostNode {
	curr := f
	for curr.parent != nil {
		p := curr.parent
		switch p.node.kind {
		case KindElement, KindFragment, KindContextProvider, KindErrorBoundary:
			found := false
			for _, sib := range p.children {
				if found {
					if n := sib.firstHostNode(); n != nil {
						return n
					}
				} else if sib == curr {
					found = true
				}
			}
			if p.node.kind == KindElement {
				return nil
			}
		}
		curr = p
	}
	return nil
}

func sameNodeType(a, b Node) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case KindElement:
		return a.el.tag == b.el.tag && a.el.ns == b.el.ns
	case KindComponent:
		return a.comp.typeKey == b.comp.typeKey
	case KindContextProvider:
		return a.provider.id == b.provider.id
	default:
		return true
	}
}

func deriveCtxValues(parent map[uint64]any, id uint64, val any) map[uint64]any {
	out := make(map[uint64]any, len(parent)+1)
	maps.Copy(out, parent)
	out[id] = val
	return out
}
