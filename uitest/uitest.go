package uitest

import (
	"fmt"
	"strings"

	"github.com/pavelgj/pogo/ui"
)

// Screen wraps a mounted or hydrated in-memory DOM tree for pure-Go component tests.
type Screen struct {
	host      *memHost
	container *memNode
	rt        *ui.Runtime
}

// Mount mounts root into a fresh in-memory DOM container.
func Mount(root ui.Node) *Screen {
	host := newMemHost()
	container := host.CreateElement("div").(*memNode)
	rt := ui.Mount(host, container, root)
	return &Screen{host: host, container: container, rt: rt}
}

// Hydrate renders root via SSR (ui.RenderToString), parses the resulting HTML into an
// in-memory DOM tree, and hydrates root onto those exact DOM nodes.
func Hydrate(root ui.Node) *Screen {
	host := newMemHost()
	container := host.CreateElement("div").(*memNode)
	ssrHTML := ui.RenderToString(root)
	parseSSRHTML(container, ssrHTML)
	rt := ui.Hydrate(host, container, root)
	return &Screen{host: host, container: container, rt: rt}
}

// Update re-renders the root tree against a new Node.
func (s *Screen) Update(root ui.Node) {
	s.rt.Update(root)
}

// Unmount unmounts the tree and runs all effect cleanups.
func (s *Screen) Unmount() {
	s.rt.Unmount()
}

// Flush executes any pending re-renders.
func (s *Screen) Flush() {
	s.rt.Flush()
}

// Text returns the concatenated text content of the rendered tree.
func (s *Screen) Text() string {
	var b strings.Builder
	s.container.textContent(&b)
	return b.String()
}

// HTML returns the inner HTML of the mounted container.
func (s *Screen) HTML() string {
	var b strings.Builder
	for _, ch := range s.container.children {
		ch.outerHTML(&b)
	}
	return b.String()
}

// ByTestID finds the first element with data-testid="<id>". Panics if not found.
func (s *Screen) ByTestID(id string) *Element {
	el := s.QueryByTestID(id)
	if el == nil {
		panic(fmt.Sprintf("uitest: no element with data-testid=%q in %s", id, s.HTML()))
	}
	return el
}

// QueryByTestID finds the first element with data-testid="<id>", or returns nil.
func (s *Screen) QueryByTestID(id string) *Element {
	n := findFirst(s.container, func(n *memNode) bool {
		return n.tag != "" && n.attrs["data-testid"] == id
	})
	if n == nil {
		return nil
	}
	return &Element{screen: s, node: n}
}

// ByTag finds the first element matching tag. Panics if not found.
func (s *Screen) ByTag(tag string) *Element {
	tag = strings.ToLower(tag)
	n := findFirst(s.container, func(n *memNode) bool {
		return n.tag == tag
	})
	if n == nil {
		panic(fmt.Sprintf("uitest: no <%s> element in %s", tag, s.HTML()))
	}
	return &Element{screen: s, node: n}
}

// AllByTag returns all elements matching tag in document order.
func (s *Screen) AllByTag(tag string) []*Element {
	tag = strings.ToLower(tag)
	var out []*Element
	findAll(s.container, func(n *memNode) bool { return n.tag == tag }, &out, s)
	return out
}

// ByText finds the first element whose text content contains substr. Panics if not found.
func (s *Screen) ByText(substr string) *Element {
	n := findFirst(s.container, func(n *memNode) bool {
		if n.tag == "" {
			return false
		}
		var b strings.Builder
		n.textContent(&b)
		return strings.Contains(b.String(), substr)
	})
	if n == nil {
		panic(fmt.Sprintf("uitest: no element containing %q in %s", substr, s.HTML()))
	}
	return &Element{screen: s, node: n}
}

// Element represents a queried DOM element inside a test Screen.
type Element struct {
	screen *Screen
	node   *memNode
}

// Tag returns the lowercase HTML tag name.
func (e *Element) Tag() string { return e.node.tag }

// Namespace returns the element's XML namespace (e.g. ui.SVGNamespace), or "".
func (e *Element) Namespace() string { return e.node.ns }

// IsFocused reports whether this element currently holds focus (via DOMRef.Focus).
func (e *Element) IsFocused() bool { return e.screen.host.focused == e.node }

// Text returns the concatenated text content of this element.
func (e *Element) Text() string {
	var b strings.Builder
	e.node.textContent(&b)
	return b.String()
}

// Attr returns the value of attribute name.
func (e *Element) Attr(name string) string {
	return e.node.attrs[name]
}

// Value returns the live value property (or value attribute) of an input element.
func (e *Element) Value() string {
	if v, ok := e.node.props["value"].(string); ok {
		return v
	}
	return e.node.attrs["value"]
}

// Checked returns the live checked property of a checkbox element.
func (e *Element) Checked() bool {
	if v, ok := e.node.props["checked"].(bool); ok {
		return v
	}
	_, ok := e.node.attrs["checked"]
	return ok
}

// Click dispatches a "click" event to the element.
func (e *Element) Click() {
	e.dispatch("click", ui.NewEvent("click", e.Value(), e.Checked(), "", nil, nil))
}

// Input updates the element's value and dispatches an "input" event.
func (e *Element) Input(value string) {
	e.node.props["value"] = value
	e.dispatch("input", ui.NewEvent("input", value, e.Checked(), "", nil, nil))
}

// Change updates the element's value and dispatches a "change" event, e.g. to
// pick an option in a <select> or commit a text field.
func (e *Element) Change(value string) {
	e.node.props["value"] = value
	e.dispatch("change", ui.NewEvent("change", value, e.Checked(), "", nil, nil))
}

// Check updates a checkbox's checked state and dispatches a "change" event.
func (e *Element) Check(checked bool) {
	e.node.props["checked"] = checked
	e.dispatch("change", ui.NewEvent("change", e.Value(), checked, "", nil, nil))
}

// Submit dispatches a "submit" event to a form element.
func (e *Element) Submit() {
	e.dispatch("submit", ui.NewEvent("submit", "", false, "", func() {}, nil))
}

// KeyDown dispatches a "keydown" event with the given key name.
func (e *Element) KeyDown(key string) {
	e.dispatch("keydown", ui.NewEvent("keydown", e.Value(), e.Checked(), key, nil, nil))
}

func (e *Element) dispatch(eventName string, evt ui.Event) {
	e.screen.host.batch(func() {
		// Copy slice in case handler triggers a re-render that modifies listeners.
		entries := append([]listenerEntry(nil), e.node.listeners[eventName]...)
		for _, entry := range entries {
			entry.fn(evt)
		}
	})
}

func findFirst(root *memNode, pred func(*memNode) bool) *memNode {
	for _, ch := range root.children {
		if pred(ch) {
			return ch
		}
		if found := findFirst(ch, pred); found != nil {
			return found
		}
	}
	return nil
}

func findAll(root *memNode, pred func(*memNode) bool, out *[]*Element, s *Screen) {
	for _, ch := range root.children {
		if pred(ch) {
			*out = append(*out, &Element{screen: s, node: ch})
		}
		findAll(ch, pred, out, s)
	}
}
