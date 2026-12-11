package ui

import (
	"maps"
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
}

type fiber struct {
	node          Node
	parent        *fiber
	parentHost    HostNode
	hostNode      HostNode
	children      []*fiber
	child         *fiber
	hooks         []any
	ctxValues     map[uint64]any
	eventCleanups map[string]func()
	unmounted     bool
}

type hydrateCursor struct {
	parent  HostNode
	current HostNode
}

// Mount renders root into container from scratch (clearing any existing children).
func Mount(host Host, container HostNode, root Node) *Runtime {
	// Clear existing container contents before fresh mount.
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
	rt.root = rt.hydrateFiber(root, nil, container, nil, cursor)
	// Remove any leftover trailing SSR nodes that don't belong to the hydrated tree.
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

	// Guard against runaway render loops triggered by effects.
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
			if f.unmounted || f.node.kind != KindComponent {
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
	ctx := &Ctx{
		rt:        rt,
		fiber:     f,
		ctxValues: f.ctxValues,
	}
	nextNode := f.node.comp.render(ctx)
	anchor := nextHostAnchor(f)
	f.child = rt.reconcileFiber(f.child, nextNode, f, f.parentHost, f.ctxValues, anchor)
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
		dom := rt.host.CreateElement(el.tag)
		f.hostNode = dom
		for k, v := range el.attrs {
			rt.host.SetAttr(dom, k, v)
		}
		for k, v := range el.props {
			rt.host.SetProp(dom, k, v)
		}
		rt.attachEvents(f, el.events)
		for _, ch := range el.children {
			cf := rt.mountFiber(ch, f, dom, ctxValues, nil)
			f.children = append(f.children, cf)
		}
		rt.host.InsertBefore(parentHost, dom, anchor)
		return f

	case KindFragment:
		for _, ch := range n.children {
			cf := rt.mountFiber(ch, f, parentHost, ctxValues, anchor)
			f.children = append(f.children, cf)
		}
		return f

	case KindContextProvider:
		childCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		f.ctxValues = childCtx
		for _, ch := range n.provider.children {
			cf := rt.mountFiber(ch, f, parentHost, childCtx, anchor)
			f.children = append(f.children, cf)
		}
		return f

	case KindComponent:
		ctx := &Ctx{
			rt:        rt,
			fiber:     f,
			ctxValues: ctxValues,
		}
		rendered := n.comp.render(ctx)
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
			// Ensure text matches in case SSR merged adjacent text nodes or differed.
			rt.host.SetText(f.hostNode, n.text)
			return f
		}
		// Fallback: insert missing text node before cursor.current.
		f.hostNode = rt.host.CreateText(n.text)
		rt.host.InsertBefore(parentHost, f.hostNode, cursor.current)
		return f

	case KindElement:
		el := n.el
		if cursor.current != nil && rt.host.NodeTag(cursor.current) == el.tag {
			dom := cursor.current
			cursor.current = rt.host.NextSibling(cursor.current)
			f.hostNode = dom
			// Sync controlled props and bind interactive event listeners.
			for k, v := range el.props {
				rt.host.SetProp(dom, k, v)
			}
			rt.attachEvents(f, el.events)

			childCursor := &hydrateCursor{
				parent:  dom,
				current: rt.host.FirstChild(dom),
			}
			for _, ch := range el.children {
				cf := rt.hydrateFiber(ch, f, dom, ctxValues, childCursor)
				f.children = append(f.children, cf)
			}
			for childCursor.current != nil {
				next := rt.host.NextSibling(childCursor.current)
				rt.host.RemoveChild(dom, childCursor.current)
				childCursor.current = next
			}
			return f
		}
		// Mismatch fallback: mount fresh element before cursor.current.
		return rt.mountFiber(n, parent, parentHost, ctxValues, cursor.current)

	case KindFragment:
		for _, ch := range n.children {
			cf := rt.hydrateFiber(ch, f, parentHost, ctxValues, cursor)
			f.children = append(f.children, cf)
		}
		return f

	case KindContextProvider:
		childCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		f.ctxValues = childCtx
		for _, ch := range n.provider.children {
			cf := rt.hydrateFiber(ch, f, parentHost, childCtx, cursor)
			f.children = append(f.children, cf)
		}
		return f

	case KindComponent:
		ctx := &Ctx{
			rt:        rt,
			fiber:     f,
			ctxValues: ctxValues,
		}
		rendered := n.comp.render(ctx)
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
		// Insert replacement before old's first host node (or anchor), then unmount old.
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
		old.children = rt.reconcileChildren(old.children, next.el.children, old, old.hostNode, ctxValues, nil)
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

	case KindComponent:
		old.node = next
		old.ctxValues = ctxValues
		ctx := &Ctx{
			rt:        rt,
			fiber:     old,
			ctxValues: ctxValues,
		}
		rendered := next.comp.render(ctx)
		old.child = rt.reconcileFiber(old.child, rendered, old, parentHost, ctxValues, anchor)
		return old
	}
	return old
}

func (rt *Runtime) reconcileChildren(oldList []*fiber, nextList []Node, parent *fiber, parentHost HostNode, ctxValues map[uint64]any, afterAnchor HostNode) []*fiber {
	// Index old keyed fibers for O(1) lookup.
	var oldKeyed map[string]*fiber
	for _, f := range oldList {
		if k := f.node.KeyValue(); k != "" {
			if oldKeyed == nil {
				oldKeyed = make(map[string]*fiber, len(oldList))
			}
			oldKeyed[k] = f
		}
	}

	used := make([]bool, len(oldList))
	usedKeyed := make(map[*fiber]bool)
	nextFibers := make([]*fiber, len(nextList))

	for i, n := range nextList {
		var matched *fiber
		if k := n.KeyValue(); k != "" {
			if f, ok := oldKeyed[k]; ok && sameNodeType(f.node, n) {
				matched = f
				usedKeyed[f] = true
			}
		} else if i < len(oldList) && oldList[i].node.KeyValue() == "" && !used[i] && sameNodeType(oldList[i].node, n) {
			matched = oldList[i]
			used[i] = true
		}

		if matched != nil {
			nextFibers[i] = rt.reconcileFiber(matched, n, parent, parentHost, ctxValues, afterAnchor)
		} else {
			nextFibers[i] = rt.mountFiber(n, parent, parentHost, ctxValues, afterAnchor)
		}
	}

	// Unmount any old fibers that were not reused.
	for i, f := range oldList {
		if f.node.KeyValue() != "" {
			if !usedKeyed[f] {
				rt.unmountFiber(f)
			}
		} else if !used[i] {
			rt.unmountFiber(f)
		}
	}

	// Ensure DOM order matches nextFibers by placing nodes right-to-left before nextAnchor.
	nextAnchor := afterAnchor
	for i := len(nextFibers) - 1; i >= 0; i-- {
		f := nextFibers[i]
		rt.placeFiberBefore(f, parentHost, nextAnchor)
		if first := f.firstHostNode(); first != nil {
			nextAnchor = first
		}
	}

	return nextFibers
}

func (rt *Runtime) placeFiberBefore(f *fiber, parentHost HostNode, anchor HostNode) {
	switch f.node.kind {
	case KindEmpty:
		return
	case KindText, KindElement:
		if f.hostNode != nil && !rt.host.SameNode(rt.host.NextSibling(f.hostNode), anchor) {
			rt.host.InsertBefore(parentHost, f.hostNode, anchor)
		}
	case KindFragment, KindContextProvider:
		curAnchor := anchor
		for i := len(f.children) - 1; i >= 0; i-- {
			rt.placeFiberBefore(f.children[i], parentHost, curAnchor)
			if first := f.children[i].firstHostNode(); first != nil {
				curAnchor = first
			}
		}
	case KindComponent:
		if f.child != nil {
			rt.placeFiberBefore(f.child, parentHost, anchor)
		}
	}
}

func (rt *Runtime) patchElement(f *fiber, next *Element) {
	old := f.node.el
	dom := f.hostNode

	// Remove deleted attributes.
	for k := range old.attrs {
		if _, ok := next.attrs[k]; !ok {
			rt.host.RemoveAttr(dom, k)
		}
	}
	// Set added or changed attributes.
	for k, v := range next.attrs {
		if oldV, ok := old.attrs[k]; !ok || oldV != v {
			rt.host.SetAttr(dom, k, v)
		}
	}
	// Always sync controlled DOM props (the user may have edited an <input> live).
	for k, v := range next.props {
		rt.host.SetProp(dom, k, v)
	}

	// Rebind event listeners so closures always see the latest render scope.
	rt.detachEvents(f)
	rt.attachEvents(f, next.events)
}

func (rt *Runtime) attachEvents(f *fiber, events map[string]func(Event)) {
	if len(events) == 0 {
		return
	}
	f.eventCleanups = make(map[string]func(), len(events))
	for name, fn := range events {
		cleanup := rt.host.AddEventListener(f.hostNode, name, fn)
		if cleanup != nil {
			f.eventCleanups[name] = cleanup
		}
	}
}

func (rt *Runtime) detachEvents(f *fiber) {
	for _, cleanup := range f.eventCleanups {
		cleanup()
	}
	f.eventCleanups = nil
}

func (rt *Runtime) unmountFiber(f *fiber) {
	if f == nil || f.unmounted {
		return
	}
	f.unmounted = true

	// Clean up component effects.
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
		rt.detachEvents(f)
		for _, ch := range f.children {
			rt.unmountSubtreeHooks(ch)
		}
		if f.hostNode != nil {
			rt.host.RemoveChild(f.parentHost, f.hostNode)
		}
	case KindFragment, KindContextProvider:
		for _, ch := range f.children {
			rt.unmountFiber(ch)
		}
	case KindComponent:
		if f.child != nil {
			rt.unmountFiber(f.child)
		}
	}
}

// unmountSubtreeHooks cleans up effects and event listeners on descendants of an
// element that is already being removed as a single parent DOM node.
func (rt *Runtime) unmountSubtreeHooks(f *fiber) {
	if f == nil || f.unmounted {
		return
	}
	f.unmounted = true
	for _, raw := range f.hooks {
		if slot, ok := raw.(*effectSlot); ok && slot.cleanup != nil {
			slot.cleanup()
			slot.cleanup = nil
		}
	}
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
	case KindFragment, KindContextProvider:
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
		case KindElement, KindFragment, KindContextProvider:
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
		return a.el.tag == b.el.tag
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
