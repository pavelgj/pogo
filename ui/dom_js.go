//go:build js && wasm

package ui

import (
	"fmt"
	"strings"
	"syscall/js"
)

const delegatedIDProp = "__pogo_id"

// BrowserHost implements Host on top of the browser DOM via syscall/js.
// Bubbling events (click, input, change, keydown, submit) use document-level
// event delegation to avoid allocating a js.Func per interactive DOM element.
type BrowserHost struct {
	doc          js.Value
	nextNodeID   int
	delegated    map[string]map[int]func(Event)
	rootBound    map[string]js.Func
	flushPending js.Func
}

// NewBrowserHost returns a Host backed by the current window.document.
func NewBrowserHost() *BrowserHost {
	return &BrowserHost{
		doc:       js.Global().Get("document"),
		delegated: make(map[string]map[int]func(Event)),
		rootBound: make(map[string]js.Func),
	}
}

// MountBrowser mounts root fresh into the DOM element matching selector.
func MountBrowser(selector string, root Node) (*Runtime, error) {
	host := NewBrowserHost()
	container := host.doc.Call("querySelector", selector)
	if container.IsNull() || container.IsUndefined() {
		return nil, fmt.Errorf("ui: container %q not found", selector)
	}
	return Mount(host, container, root), nil
}

// HydrateBrowser hydrates SSR HTML inside the DOM element matching selector.
func HydrateBrowser(selector string, root Node) (*Runtime, error) {
	host := NewBrowserHost()
	container := host.doc.Call("querySelector", selector)
	if container.IsNull() || container.IsUndefined() {
		return nil, fmt.Errorf("ui: container %q not found", selector)
	}
	return Hydrate(host, container, root), nil
}

func (h *BrowserHost) CreateElement(tag string) HostNode {
	return h.doc.Call("createElement", tag)
}

func (h *BrowserHost) CreateElementNS(ns, tag string) HostNode {
	return h.doc.Call("createElementNS", ns, tag)
}

func (h *BrowserHost) Focus(node HostNode) {
	node.(js.Value).Call("focus")
}

func (h *BrowserHost) Blur(node HostNode) {
	node.(js.Value).Call("blur")
}

func (h *BrowserHost) ScrollIntoView(node HostNode) {
	node.(js.Value).Call("scrollIntoView")
}

func (h *BrowserHost) CreateText(text string) HostNode {
	return h.doc.Call("createTextNode", text)
}

// Attrs reads an element's attributes (HostHydrator).
func (h *BrowserHost) Attrs(node HostNode) map[string]string {
	list := node.(js.Value).Get("attributes")
	n := list.Length()
	out := make(map[string]string, n)
	for i := 0; i < n; i++ {
		a := list.Index(i)
		out[a.Get("name").String()] = a.Get("value").String()
	}
	return out
}

// HydrationMismatch logs patched SSR/client differences, only under `pogo dev`
// (detected by its live-reload script) so production consoles stay quiet.
func (h *BrowserHost) HydrationMismatch(msg string) {
	if js.Global().Get("__pogoDevError").Type() != js.TypeFunction {
		return
	}
	if c := js.Global().Get("console"); c.Truthy() {
		c.Call("warn", msg)
	}
}

func (h *BrowserHost) SetAttr(node HostNode, name, value string) {
	node.(js.Value).Call("setAttribute", name, value)
}

func (h *BrowserHost) RemoveAttr(node HostNode, name string) {
	node.(js.Value).Call("removeAttribute", name)
}

func (h *BrowserHost) SetProp(node HostNode, name string, value any) {
	node.(js.Value).Set(name, value)
}

func (h *BrowserHost) SetText(node HostNode, text string) {
	node.(js.Value).Set("nodeValue", text)
}

func isDelegatedEvent(event string) bool {
	switch event {
	case "click", "input", "change", "keydown", "keyup", "submit":
		return true
	default:
		return false
	}
}

func (h *BrowserHost) ensureRootListener(event string) {
	if _, ok := h.rootBound[event]; ok {
		return
	}
	h.delegated[event] = make(map[int]func(Event))
	cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		jsEvt := args[0]
		table := h.delegated[event]
		if len(table) == 0 {
			return nil
		}
		stopped := false
		evt := wrapJSEvent(event, jsEvt, &stopped)

		cur := jsEvt.Get("target")
		for !cur.IsNull() && !cur.IsUndefined() {
			if idVal := cur.Get(delegatedIDProp); idVal.Type() == js.TypeNumber {
				if fn, ok := table[idVal.Int()]; ok {
					fn(evt)
					if stopped {
						break
					}
				}
			}
			cur = cur.Get("parentNode")
		}
		return nil
	})
	h.doc.Call("addEventListener", event, cb)
	h.rootBound[event] = cb
}

func (h *BrowserHost) AddEventListener(node HostNode, event string, handler func(Event)) func() {
	el := node.(js.Value)
	if isDelegatedEvent(event) {
		h.ensureRootListener(event)
		var id int
		if idVal := el.Get(delegatedIDProp); idVal.Type() == js.TypeNumber {
			id = idVal.Int()
		} else {
			h.nextNodeID++
			id = h.nextNodeID
			el.Set(delegatedIDProp, id)
		}
		h.delegated[event][id] = handler
		return func() {
			delete(h.delegated[event], id)
		}
	}

	// Non-bubbling events (e.g. focus, blur) attach directly to the element.
	cb := js.FuncOf(func(_ js.Value, args []js.Value) any {
		var jsEvt js.Value
		if len(args) > 0 {
			jsEvt = args[0]
		}
		stopped := false
		handler(wrapJSEvent(event, jsEvt, &stopped))
		return nil
	})
	el.Call("addEventListener", event, cb)
	return func() {
		el.Call("removeEventListener", event, cb)
		cb.Release()
	}
}

func wrapJSEvent(event string, jsEvt js.Value, stopped *bool) Event {
	var val string
	var checked bool
	var key string
	var button int
	var ctrlKey, metaKey, shiftKey, altKey bool
	if !jsEvt.IsUndefined() && !jsEvt.IsNull() {
		target := jsEvt.Get("target")
		if !target.IsUndefined() && !target.IsNull() {
			if v := target.Get("value"); v.Type() == js.TypeString {
				val = v.String()
			}
			if c := target.Get("checked"); c.Type() == js.TypeBoolean {
				checked = c.Bool()
			}
		}
		if k := jsEvt.Get("key"); k.Type() == js.TypeString {
			key = k.String()
		}
		if b := jsEvt.Get("button"); b.Type() == js.TypeNumber {
			button = b.Int()
		}
		if v := jsEvt.Get("ctrlKey"); v.Type() == js.TypeBoolean {
			ctrlKey = v.Bool()
		}
		if v := jsEvt.Get("metaKey"); v.Type() == js.TypeBoolean {
			metaKey = v.Bool()
		}
		if v := jsEvt.Get("shiftKey"); v.Type() == js.TypeBoolean {
			shiftKey = v.Bool()
		}
		if v := jsEvt.Get("altKey"); v.Type() == js.TypeBoolean {
			altKey = v.Bool()
		}
	}
	evt := NewEvent(
		event,
		val,
		checked,
		key,
		func() {
			if !jsEvt.IsUndefined() && !jsEvt.IsNull() {
				jsEvt.Call("preventDefault")
			}
		},
		func() {
			*stopped = true
			if !jsEvt.IsUndefined() && !jsEvt.IsNull() {
				jsEvt.Call("stopPropagation")
			}
		},
	)
	evt.Button = button
	evt.CtrlKey = ctrlKey
	evt.MetaKey = metaKey
	evt.ShiftKey = shiftKey
	evt.AltKey = altKey
	if !jsEvt.IsUndefined() && !jsEvt.IsNull() {
		if x := jsEvt.Get("clientX"); x.Type() == js.TypeNumber {
			evt.ClientX = x.Float()
			evt.ClientY = jsEvt.Get("clientY").Float()
			evt.OffsetX = jsEvt.Get("offsetX").Float()
			evt.OffsetY = jsEvt.Get("offsetY").Float()
		}
	}
	return evt
}

func (h *BrowserHost) InsertBefore(parent, child, before HostNode) {
	p := parent.(js.Value)
	c := child.(js.Value)
	if before == nil {
		p.Call("appendChild", c)
		return
	}
	p.Call("insertBefore", c, before.(js.Value))
}

func (h *BrowserHost) RemoveChild(parent, child HostNode) {
	parent.(js.Value).Call("removeChild", child.(js.Value))
}

func (h *BrowserHost) FirstChild(parent HostNode) HostNode {
	v := parent.(js.Value).Get("firstChild")
	if v.IsNull() || v.IsUndefined() {
		return nil
	}
	return v
}

func (h *BrowserHost) NextSibling(node HostNode) HostNode {
	v := node.(js.Value).Get("nextSibling")
	if v.IsNull() || v.IsUndefined() {
		return nil
	}
	return v
}

func (h *BrowserHost) NodeTag(node HostNode) string {
	v := node.(js.Value)
	if v.Get("nodeType").Int() != 1 {
		return ""
	}
	return strings.ToLower(v.Get("tagName").String())
}

func (h *BrowserHost) SameNode(a, b HostNode) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.(js.Value).Equal(b.(js.Value))
}

func (h *BrowserHost) ScheduleFlush(fn func()) {
	var cb js.Func
	cb = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		defer cb.Release()
		fn()
		return nil
	})
	js.Global().Call("queueMicrotask", cb)
}
