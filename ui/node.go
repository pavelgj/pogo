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

// Element represents a virtual HTML element.
type Element struct {
	tag      string
	key      string
	attrs    map[string]string
	props    map[string]any
	events   map[string]func(Event)
	children []Node
}

// Tag returns the HTML tag name.
func (e *Element) Tag() string { return e.tag }

// Attrs returns the element's HTML attributes.
func (e *Element) Attrs() map[string]string { return e.attrs }

// Props returns the element's live DOM properties (e.g. value, checked).
func (e *Element) Props() map[string]any { return e.props }

// Children returns the element's child nodes.
func (e *Element) Children() []Node { return e.children }

func (e *Element) setAttr(name, value string) {
	if e.attrs == nil {
		e.attrs = make(map[string]string)
	}
	e.attrs[name] = value
}

func (e *Element) setProp(name string, value any) {
	if e.props == nil {
		e.props = make(map[string]any)
	}
	e.props[name] = value
}

func (e *Element) setEvent(name string, fn func(Event)) {
	if fn == nil {
		return
	}
	if e.events == nil {
		e.events = make(map[string]func(Event))
	}
	e.events[name] = fn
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
		return itemFunc(func(*Element) {})
	}
	return item
}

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
