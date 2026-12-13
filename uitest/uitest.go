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
func Mount(root ui.Node, opts ...Option) *Screen {
	host := newMemHost(opts)
	container := host.CreateElement("div").(*memNode)
	var rt *ui.Runtime
	host.batch(func() { rt = ui.Mount(host, container, root) })
	return &Screen{host: host, container: container, rt: rt}
}

// Hydrate renders root via SSR (ui.RenderToString), parses the resulting HTML into an
// in-memory DOM tree, and hydrates root onto those exact DOM nodes.
func Hydrate(root ui.Node, opts ...Option) *Screen {
	return HydrateHTML(ui.RenderToString(root), root, opts...)
}

// HydrateHTML hydrates root onto the given server markup, e.g. to check how the
// client handles SSR output rendered with different data. Differences that
// hydration patched are listed by HydrationMismatches.
func HydrateHTML(ssrHTML string, root ui.Node, opts ...Option) *Screen {
	host := newMemHost(opts)
	container := host.CreateElement("div").(*memNode)
	parseSSRHTML(container, ssrHTML)
	var rt *ui.Runtime
	host.batch(func() { rt = ui.Hydrate(host, container, root) })
	return &Screen{host: host, container: container, rt: rt}
}

// HydrationMismatches returns the attribute differences between the server
// markup and the client render that hydration patched (empty when they agree).
func (s *Screen) HydrationMismatches() []string {
	return s.host.mismatches
}

// Update re-renders the root tree against a new Node.
func (s *Screen) Update(root ui.Node) {
	s.host.batch(func() { s.rt.Update(root) })
}

// Unmount unmounts the tree and runs all effect cleanups.
func (s *Screen) Unmount() {
	s.host.batch(s.rt.Unmount)
}

// Flush executes any pending re-renders.
func (s *Screen) Flush() {
	s.host.batch(s.rt.Flush)
}

// Text returns the concatenated text content of the rendered tree.
func (s *Screen) Text() string {
	var b strings.Builder
	s.host.read(func() { s.container.textContent(&b) })
	return b.String()
}

// HTML returns the inner HTML of the mounted container.
func (s *Screen) HTML() string {
	var b strings.Builder
	s.host.read(func() {
		for _, ch := range s.container.children {
			ch.outerHTML(&b)
		}
	})
	return b.String()
}

// ByTestID finds the first element with data-testid="<id>". Panics if not found.
func (s *Screen) ByTestID(id string) *Element { return mustFind(s, s.container, byTestID(id)) }

// QueryByTestID finds the first element with data-testid="<id>", or returns nil.
func (s *Screen) QueryByTestID(id string) *Element { return query(s, s.container, byTestID(id)) }

// AllByTestID returns all elements with data-testid="<id>" in document order,
// e.g. the rows of a list that share one test id.
func (s *Screen) AllByTestID(id string) []*Element { return queryAll(s, s.container, byTestID(id)) }

// ByTag finds the first element matching tag. Panics if not found.
func (s *Screen) ByTag(tag string) *Element { return mustFind(s, s.container, byTag(tag)) }

// AllByTag returns all elements matching tag in document order.
func (s *Screen) AllByTag(tag string) []*Element { return queryAll(s, s.container, byTag(tag)) }

// ByText finds the first element whose text content contains substr. Panics if not found.
func (s *Screen) ByText(substr string) *Element { return mustFind(s, s.container, byText(substr)) }

// ByTestID finds the first descendant of e with data-testid="<id>". Panics if
// not found. Scoped queries help when ids repeat, e.g. per-row buttons:
//
//	row := screen.AllByTestID("row")[2]
//	row.ByTestID("delete").Click()
func (e *Element) ByTestID(id string) *Element { return mustFind(e.screen, e.node, byTestID(id)) }

// QueryByTestID finds the first descendant of e with data-testid="<id>", or returns nil.
func (e *Element) QueryByTestID(id string) *Element { return query(e.screen, e.node, byTestID(id)) }

// AllByTestID returns all descendants of e with data-testid="<id>".
func (e *Element) AllByTestID(id string) []*Element { return queryAll(e.screen, e.node, byTestID(id)) }

// ByTag finds the first descendant of e matching tag. Panics if not found.
func (e *Element) ByTag(tag string) *Element { return mustFind(e.screen, e.node, byTag(tag)) }

// AllByTag returns all descendants of e matching tag.
func (e *Element) AllByTag(tag string) []*Element { return queryAll(e.screen, e.node, byTag(tag)) }

// ByText finds the first descendant of e whose text contains substr. Panics if not found.
func (e *Element) ByText(substr string) *Element { return mustFind(e.screen, e.node, byText(substr)) }

// matcher pairs a predicate with a description used in "not found" panics.
type matcher struct {
	desc string
	pred func(*memNode) bool
}

func byTestID(id string) matcher {
	return matcher{fmt.Sprintf("element with data-testid=%q", id), func(n *memNode) bool {
		return n.tag != "" && n.attrs["data-testid"] == id
	}}
}

func byTag(tag string) matcher {
	return matcher{fmt.Sprintf("<%s> element", tag), func(n *memNode) bool { return n.tag != "" && strings.EqualFold(n.tag, tag) }}
}

func byText(substr string) matcher {
	return matcher{fmt.Sprintf("element containing %q", substr), func(n *memNode) bool {
		if n.tag == "" {
			return false
		}
		var b strings.Builder
		n.textContent(&b)
		return strings.Contains(b.String(), substr)
	}}
}

func query(s *Screen, root *memNode, m matcher) *Element {
	var n *memNode
	s.host.read(func() { n = findFirst(root, m.pred) })
	if n != nil {
		return &Element{screen: s, node: n}
	}
	return nil
}

func mustFind(s *Screen, root *memNode, m matcher) *Element {
	el := query(s, root, m)
	if el == nil {
		var b strings.Builder
		s.host.read(func() {
			for _, ch := range root.children {
				ch.outerHTML(&b)
			}
		})
		panic(fmt.Sprintf("uitest: no %s in %s", m.desc, b.String()))
	}
	return el
}

func queryAll(s *Screen, root *memNode, m matcher) []*Element {
	var out []*Element
	s.host.read(func() { findAll(root, m.pred, &out, s) })
	return out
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

// HasAttr reports whether attribute name is set, e.g. a dialog's "open".
func (e *Element) HasAttr(name string) bool {
	_, ok := e.node.attrs[name]
	return ok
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
	e.setAndDispatch(func() { e.node.props["value"] = value }, "input", ui.NewEvent("input", value, e.Checked(), "", nil, nil))
}

// Change updates the element's value and dispatches a "change" event, e.g. to
// pick an option in a <select> or commit a text field.
func (e *Element) Change(value string) {
	e.setAndDispatch(func() { e.node.props["value"] = value }, "change", ui.NewEvent("change", value, e.Checked(), "", nil, nil))
}

// Check updates a checkbox's checked state and dispatches a "change" event.
func (e *Element) Check(checked bool) {
	e.setAndDispatch(func() { e.node.props["checked"] = checked }, "change", ui.NewEvent("change", e.Value(), checked, "", nil, nil))
}

// Submit dispatches a "submit" event to a form element.
func (e *Element) Submit() {
	e.dispatch("submit", ui.NewEvent("submit", "", false, "", func() {}, nil))
}

// Dispatch fires evt at the element's listeners for evt.Type, for events
// without a dedicated helper or to set modifiers and pointer coordinates:
//
//	el.Dispatch(ui.Event{Type: "keydown", Key: "k", MetaKey: true})
//	el.Dispatch(ui.Event{Type: "mousemove", OffsetX: 40, OffsetY: 12})
//
// PreventDefault and StopPropagation are no-ops on such events. Like the other
// helpers, Dispatch does not bubble.
func (e *Element) Dispatch(evt ui.Event) {
	e.dispatch(evt.Type, evt)
}

// KeyDown dispatches a "keydown" event with the given key name.
func (e *Element) KeyDown(key string) {
	e.dispatch("keydown", ui.NewEvent("keydown", e.Value(), e.Checked(), key, nil, nil))
}

func (e *Element) dispatch(eventName string, evt ui.Event) {
	e.setAndDispatch(nil, eventName, evt)
}

// setAndDispatch applies the user's DOM change (if any) and fires the event in
// one batch, so a flush from another goroutine can't land in between.
func (e *Element) setAndDispatch(set func(), eventName string, evt ui.Event) {
	h := e.screen.host
	h.batch(func() {
		if set != nil {
			set()
		}
		h.fire(e.node.listeners[eventName], evt)
	})
}

// DispatchDocument fires evt at document-level listeners (UseDocumentEvent,
// UseHotkey). Set TargetEditable to simulate a keystroke in a text field:
//
//	screen.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true})
//	screen.DispatchDocument(ui.Event{Type: "keydown", Key: "/", TargetEditable: true})
func (s *Screen) DispatchDocument(evt ui.Event) {
	s.host.batch(func() { s.host.fire(s.host.docListeners[evt.Type], evt) })
}

// Layout holds the element metrics DOMRef reads. The in-memory DOM has no
// layout engine, so tests set them with Element.SetLayout.
type Layout struct {
	ScrollHeight, ClientHeight, ClientWidth float64
}

// SetLayout fakes the element's size for DOMRef.ScrollHeight, ClientHeight
// and ClientWidth (and the range SetScrollTop clamps to).
func (e *Element) SetLayout(l Layout) { e.node.layout = l }

// ScrollTop returns the element's scroll offset (see DOMRef.SetScrollTop).
func (e *Element) ScrollTop() float64 { return e.node.scrollTop }

// Scroll simulates the user scrolling the element to top: it updates the
// offset (clamped to the Layout) and dispatches a "scroll" event.
func (e *Element) Scroll(top float64) {
	h := e.screen.host
	e.setAndDispatch(func() { h.SetScrollTop(e.node, top) }, "scroll", ui.NewEvent("scroll", "", false, "", nil, nil))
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
