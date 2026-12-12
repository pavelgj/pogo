package ui

// NodeKind identifies the variant of a virtual DOM Node.
type NodeKind uint8

const (
	KindEmpty NodeKind = iota
	KindText
	KindElement
	KindFragment
	KindComponent
	KindContextProvider
	KindErrorBoundary
)

// Item is anything that can be passed to an element builder (child Node,
// attribute, DOM property, event handler, or key).
type Item interface {
	applyTo(el *Element)
}

// Node is a virtual DOM node. Its zero value is an empty node that renders nothing.
type Node struct {
	kind     NodeKind
	key      string
	text     string
	el       *Element
	children []Node
	comp     *componentNode
	provider *providerNode
	boundary *boundaryNode
}

type boundaryNode struct {
	fallback func(err any) Node
	children []Node
}

// ErrorBoundary catches panics thrown while rendering descendant components
// (on both SSR and client) and renders fallback(err) instead of crashing the app.
func ErrorBoundary(fallback func(err any) Node, children ...Node) Node {
	filtered := make([]Node, 0, len(children))
	for _, ch := range children {
		if ch.kind != KindEmpty {
			filtered = append(filtered, ch)
		}
	}
	return Node{
		kind: KindErrorBoundary,
		boundary: &boundaryNode{
			fallback: fallback,
			children: filtered,
		},
	}
}

// Kind returns the NodeKind of n.
func (n Node) Kind() NodeKind { return n.kind }

// KeyValue returns the reconciliation key attached to n, if any.
func (n Node) KeyValue() string {
	if n.key != "" {
		return n.key
	}
	if n.el != nil {
		return n.el.key
	}
	return ""
}

func (n Node) applyTo(el *Element) {
	if n.kind == KindEmpty {
		return
	}
	el.children = append(el.children, n)
}

type attrKV struct {
	name  string
	value string
}

type propKV struct {
	name  string
	value any
}

type eventKV struct {
	name string
	fn   func(Event)
}

// Element represents a virtual HTML element.
// Attributes, props, and events are stored in small slices instead of maps because
// most elements have 0-2 entries, avoiding per-element map allocations during renders.
type Element struct {
	tag      string
	ns       string
	key      string
	attrs    []attrKV
	props    []propKV
	events   []eventKV
	children []Node
	rawHTML  string
	hasRaw   bool
	domRef   *DOMRef
}

// Tag returns the HTML tag name.
func (e *Element) Tag() string { return e.tag }

// Children returns the element's child nodes.
func (e *Element) Children() []Node { return e.children }

func (e *Element) getAttr(name string) (string, bool) {
	for _, a := range e.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

func (e *Element) setAttr(name, value string) {
	for i := range e.attrs {
		if e.attrs[i].name == name {
			e.attrs[i].value = value
			return
		}
	}
	e.attrs = append(e.attrs, attrKV{name: name, value: value})
}

func (e *Element) setProp(name string, value any) {
	for i := range e.props {
		if e.props[i].name == name {
			e.props[i].value = value
			return
		}
	}
	e.props = append(e.props, propKV{name: name, value: value})
}

func (e *Element) hasProp(name string) bool {
	for _, p := range e.props {
		if p.name == name {
			return true
		}
	}
	return false
}

func (e *Element) setEvent(name string, fn func(Event)) {
	if fn == nil {
		return
	}
	for i := range e.events {
		if e.events[i].name == name {
			e.events[i].fn = fn
			return
		}
	}
	e.events = append(e.events, eventKV{name: name, fn: fn})
}

type itemFunc func(*Element)

func (f itemFunc) applyTo(el *Element) { f(el) }

// Empty returns an empty node that renders nothing.
func Empty() Node {
	return Node{kind: KindEmpty}
}

// Keyed attaches a reconciliation key to any node (element, component, or fragment).
func Keyed(key string, n Node) Node {
	n.key = key
	return n
}

// Key attaches a reconciliation key directly inside an element builder.
func Key(key string) Item {
	return itemFunc(func(el *Element) {
		el.key = key
	})
}

// Fragment groups multiple child nodes without adding an extra DOM element.
func Fragment(children ...Node) Node {
	filtered := make([]Node, 0, len(children))
	for _, ch := range children {
		if ch.kind != KindEmpty {
			filtered = append(filtered, ch)
		}
	}
	if len(filtered) == 0 {
		return Empty()
	}
	return Node{
		kind:     KindFragment,
		children: filtered,
	}
}

// Items bundles multiple Items into a single Item.
func Items(items ...Item) Item {
	return itemFunc(func(el *Element) {
		for _, it := range items {
			if it != nil {
				it.applyTo(el)
			}
		}
	})
}

// If returns node when cond is true, otherwise Empty().
func If(cond bool, node Node) Node {
	if cond {
		return node
	}
	return Empty()
}

// When lazily calls fn() when cond is true, otherwise returns Empty().
func When(cond bool, fn func() Node) Node {
	if cond {
		return fn()
	}
	return Empty()
}

// IfItem applies item to an element only when cond is true.
func IfItem(cond bool, item Item) Item {
	if !cond || item == nil {
		return noopItem
	}
	return item
}

var noopItem Item = itemFunc(func(*Element) {})

// Map transforms a slice into a Fragment of child nodes.
func Map[T any](items []T, fn func(item T, index int) Node) Node {
	if len(items) == 0 {
		return Empty()
	}
	children := make([]Node, 0, len(items))
	for i, it := range items {
		n := fn(it, i)
		if n.kind != KindEmpty {
			children = append(children, n)
		}
	}
	return Fragment(children...)
}
