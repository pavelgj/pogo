package uitest

import (
	"html"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pavelgj/pogo/ui"
)

type listenerEntry struct {
	id int
	fn func(ui.Event)
}

type memNode struct {
	tag       string // empty for text nodes
	ns        string
	text      string
	attrs     map[string]string
	props     map[string]any
	listeners map[string][]listenerEntry
	parent    *memNode
	children  []*memNode
	layout    Layout
	scrollTop float64
}

type memHost struct {
	// tree serializes work on the in-memory DOM, which is single-threaded like
	// a browser's. Setters may run on other goroutines (RPC results, real
	// timers), so ScheduleFlush never blocks: it queues the flush, and whoever
	// holds tree runs the queue before releasing it.
	tree    sync.Mutex
	pendMu  sync.Mutex
	pending []func()

	nextListenerID int
	focused        *memNode
	mismatches     []string
	clock          *Clock
	docListeners   map[string][]listenerEntry
	appleKeyboard  bool
}

func newMemHost(opts []Option) *memHost {
	h := &memHost{}
	for _, o := range opts {
		o(h)
	}
	return h
}

// AfterFunc implements ui.HostClock. Fake-clock callbacks run in a batch so
// their state updates flush once, like an event handler's.
func (h *memHost) AfterFunc(d time.Duration, fn func()) (stop func()) {
	if h.clock != nil {
		return h.clock.afterFunc(d, func() { h.batch(fn) })
	}
	t := time.AfterFunc(d, fn)
	return func() { t.Stop() }
}

func (h *memHost) CreateElement(tag string) ui.HostNode {
	return &memNode{
		tag:       strings.ToLower(tag),
		attrs:     make(map[string]string),
		props:     make(map[string]any),
		listeners: make(map[string][]listenerEntry),
	}
}

func (h *memHost) CreateElementNS(ns, tag string) ui.HostNode {
	return &memNode{
		tag:       strings.ToLower(tag),
		ns:        ns,
		attrs:     make(map[string]string),
		props:     make(map[string]any),
		listeners: make(map[string][]listenerEntry),
	}
}

func (h *memHost) Focus(node ui.HostNode) {
	h.focused = node.(*memNode)
}

func (h *memHost) Blur(node ui.HostNode) {
	if h.focused == node.(*memNode) {
		h.focused = nil
	}
}

func (h *memHost) ScrollIntoView(ui.HostNode) {}

// Layout metrics come from Element.SetLayout (memhost has no layout engine).
func (h *memHost) ScrollTop(node ui.HostNode) float64 { return node.(*memNode).scrollTop }

func (h *memHost) SetScrollTop(node ui.HostNode, top float64) {
	n := node.(*memNode)
	n.scrollTop = max(0, min(top, n.layout.ScrollHeight-n.layout.ClientHeight))
}

func (h *memHost) ScrollHeight(node ui.HostNode) float64 { return node.(*memNode).layout.ScrollHeight }
func (h *memHost) ClientHeight(node ui.HostNode) float64 { return node.(*memNode).layout.ClientHeight }
func (h *memHost) ClientWidth(node ui.HostNode) float64  { return node.(*memNode).layout.ClientWidth }

// ShowModal and Close toggle the open attribute. Close fires "close" like the
// browser (synchronously here; the browser queues it).
func (h *memHost) ShowModal(node ui.HostNode) {
	n := node.(*memNode)
	if _, open := n.attrs["open"]; !open {
		h.SetAttr(n, "open", "")
	}
}

func (h *memHost) Close(node ui.HostNode) {
	n := node.(*memNode)
	if _, open := n.attrs["open"]; !open {
		return
	}
	delete(n.attrs, "open")
	h.fire(n.listeners["close"], ui.NewEvent("close", "", false, "", nil, nil))
}

func (h *memHost) AddDocumentListener(event string, handler func(ui.Event)) func() {
	if h.docListeners == nil {
		h.docListeners = make(map[string][]listenerEntry)
	}
	h.nextListenerID++
	id := h.nextListenerID
	h.docListeners[event] = append(h.docListeners[event], listenerEntry{id: id, fn: handler})
	return func() { h.docListeners[event] = removeListener(h.docListeners[event], id) }
}

func (h *memHost) AppleKeyboard() bool { return h.appleKeyboard }

// fire runs listeners. The caller holds the tree (a batch, or runtime work
// like DOMRef.Close), so their state updates flush once afterwards.
func (h *memHost) fire(listeners []listenerEntry, evt ui.Event) {
	// Copy in case a handler re-renders and changes the listener list.
	for _, entry := range append([]listenerEntry(nil), listeners...) {
		entry.fn(evt)
	}
}

func removeListener(list []listenerEntry, id int) []listenerEntry {
	for i, entry := range list {
		if entry.id == id {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

func (h *memHost) CreateText(text string) ui.HostNode {
	return &memNode{text: text}
}

func (h *memHost) SetAttr(node ui.HostNode, name, value string) {
	n := node.(*memNode)
	if n.attrs == nil {
		n.attrs = make(map[string]string)
	}
	n.attrs[name] = value
}

func (h *memHost) RemoveAttr(node ui.HostNode, name string) {
	delete(node.(*memNode).attrs, name)
}

func (h *memHost) Attrs(node ui.HostNode) map[string]string {
	return maps.Clone(node.(*memNode).attrs)
}

func (h *memHost) HydrationMismatch(msg string) {
	h.mismatches = append(h.mismatches, msg)
}

func (h *memHost) SetProp(node ui.HostNode, name string, value any) {
	n := node.(*memNode)
	if n.props == nil {
		n.props = make(map[string]any)
	}
	if s, ok := value.(string); ok && name == "value" && n.tag == "select" && !hasOption(n, s) {
		// Like a browser: a value no <option> carries (yet) selects nothing.
		value = ""
	}
	n.props[name] = value
	if name == "innerHTML" {
		if raw, ok := value.(string); ok {
			n.children = nil
			parseSSRHTML(n, raw)
		}
	}
}

func (h *memHost) SetText(node ui.HostNode, text string) {
	node.(*memNode).text = text
}

func (h *memHost) AddEventListener(node ui.HostNode, event string, handler func(ui.Event)) func() {
	n := node.(*memNode)
	if n.listeners == nil {
		n.listeners = make(map[string][]listenerEntry)
	}
	h.nextListenerID++
	id := h.nextListenerID
	n.listeners[event] = append(n.listeners[event], listenerEntry{id: id, fn: handler})
	return func() { n.listeners[event] = removeListener(n.listeners[event], id) }
}

func (h *memHost) InsertBefore(parent, child, before ui.HostNode) {
	p := parent.(*memNode)
	c := child.(*memNode)
	if c.parent != nil {
		removeChildNode(c.parent, c)
	}
	c.parent = p
	if before == nil {
		p.children = append(p.children, c)
		return
	}
	b := before.(*memNode)
	for i, existing := range p.children {
		if existing == b {
			p.children = append(p.children, nil)
			copy(p.children[i+1:], p.children[i:])
			p.children[i] = c
			return
		}
	}
	p.children = append(p.children, c)
}

func (h *memHost) RemoveChild(parent, child ui.HostNode) {
	removeChildNode(parent.(*memNode), child.(*memNode))
}

func removeChildNode(p, c *memNode) {
	for i, existing := range p.children {
		if existing == c {
			p.children = append(p.children[:i], p.children[i+1:]...)
			c.parent = nil
			return
		}
	}
}

func (h *memHost) FirstChild(parent ui.HostNode) ui.HostNode {
	p := parent.(*memNode)
	if len(p.children) == 0 {
		return nil
	}
	return p.children[0]
}

func (h *memHost) NextSibling(node ui.HostNode) ui.HostNode {
	n := node.(*memNode)
	if n.parent == nil {
		return nil
	}
	for i, ch := range n.parent.children {
		if ch == n {
			if i+1 < len(n.parent.children) {
				return n.parent.children[i+1]
			}
			return nil
		}
	}
	return nil
}

func (h *memHost) NodeTag(node ui.HostNode) string {
	// Lowercase like BrowserHost, even for parsed camelCase SVG tags.
	return strings.ToLower(node.(*memNode).tag)
}

func (h *memHost) SameNode(a, b ui.HostNode) bool {
	return a == b
}

func (h *memHost) ScheduleFlush(fn func()) {
	h.pendMu.Lock()
	h.pending = append(h.pending, fn)
	h.pendMu.Unlock()
	if h.tree.TryLock() {
		h.runAndRelease(nil)
	}
}

// batch runs fn holding the tree, then the flushes scheduled meanwhile (from
// any goroutine), so a handler's state updates re-render once. Not reentrant:
// calling a Screen or Element action from inside a handler deadlocks.
func (h *memHost) batch(fn func()) {
	h.tree.Lock()
	h.runAndRelease(fn)
}

// read runs fn holding the tree, so queries don't see a half-applied flush.
func (h *memHost) read(fn func()) {
	h.tree.Lock()
	defer h.tree.Unlock()
	fn()
}

func (h *memHost) runAndRelease(fn func()) {
	for {
		released := false
		func() {
			// A panicking handler or render fails the test; unlock so cleanup
			// (Unmount, deferred queries) doesn't hang.
			defer func() {
				if !released {
					h.tree.Unlock()
				}
			}()
			if fn != nil {
				fn()
			}
			for {
				h.pendMu.Lock()
				fns := h.pending
				h.pending = nil
				h.pendMu.Unlock()
				if len(fns) == 0 {
					break
				}
				for _, f := range fns {
					f()
				}
			}
			released = true
			h.tree.Unlock()
		}()
		// A flush queued between the last drain and Unlock found the tree
		// busy; take it back unless another goroutine already has.
		h.pendMu.Lock()
		more := len(h.pending) > 0
		h.pendMu.Unlock()
		if !more || !h.tree.TryLock() {
			return
		}
		fn = nil
	}
}

// hasOption reports whether an <option> under n has value v (its value
// attribute, or its text when it has none).
func hasOption(n *memNode, v string) bool {
	for _, ch := range n.children {
		if ch.tag == "option" {
			ov, ok := ch.attrs["value"]
			if !ok {
				var b strings.Builder
				ch.textContent(&b)
				ov = b.String()
			}
			if ov == v {
				return true
			}
		}
		if hasOption(ch, v) {
			return true
		}
	}
	return false
}

func (n *memNode) textContent(b *strings.Builder) {
	if n.tag == "" {
		b.WriteString(n.text)
		return
	}
	for _, ch := range n.children {
		ch.textContent(b)
	}
}

func (n *memNode) outerHTML(b *strings.Builder) {
	if n.tag == "" {
		b.WriteString(html.EscapeString(n.text))
		return
	}
	b.WriteByte('<')
	b.WriteString(n.tag)
	if len(n.attrs) > 0 {
		keys := make([]string, 0, len(n.attrs))
		for k := range n.attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := n.attrs[k]
			if v == "" && isBoolAttr(k) {
				b.WriteByte(' ')
				b.WriteString(k)
				continue
			}
			b.WriteByte(' ')
			b.WriteString(k)
			b.WriteString(`="`)
			b.WriteString(html.EscapeString(v))
			b.WriteByte('"')
		}
	}
	b.WriteByte('>')
	if isVoidTag(n.tag) {
		return
	}
	for _, ch := range n.children {
		ch.outerHTML(b)
	}
	b.WriteString("</")
	b.WriteString(n.tag)
	b.WriteByte('>')
}

func isVoidTag(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func isBoolAttr(name string) bool {
	switch name {
	case "autofocus", "checked", "disabled", "hidden", "multiple", "readonly", "required", "selected":
		return true
	default:
		return false
	}
}
