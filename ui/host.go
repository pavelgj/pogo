package ui

// HostNode is an opaque handle to a real DOM node (js.Value in browser WASM,
// or an in-memory node in uitest).
type HostNode any

// Host abstracts DOM manipulation so the same reconciler runs in the browser
// (via syscall/js) and in pure-Go unit tests (uitest).
type Host interface {
	CreateElement(tag string) HostNode
	CreateElementNS(ns, tag string) HostNode
	CreateText(text string) HostNode
	SetAttr(node HostNode, name, value string)
	RemoveAttr(node HostNode, name string)
	SetProp(node HostNode, name string, value any)
	SetText(node HostNode, text string)
	AddEventListener(node HostNode, event string, handler func(Event)) (cleanup func())
	InsertBefore(parent, child, before HostNode)
	RemoveChild(parent, child HostNode)

	// Tree inspection used for SSR hydration and node ordering.
	FirstChild(parent HostNode) HostNode
	NextSibling(node HostNode) HostNode
	NodeTag(node HostNode) string // lowercase tag for elements, "" for text/other nodes
	// SameNode compares two HostNodes safely (syscall/js.Value cannot use ==).
	SameNode(a, b HostNode) bool

	// ScheduleFlush schedules a batched re-render flush (e.g. queueMicrotask in browser,
	// or synchronous callback in tests).
	ScheduleFlush(fn func())
}

// HostActions is optionally implemented by Host drivers to support imperative
// DOM element actions via DOMRef (Focus, Blur, ScrollIntoView).
type HostActions interface {
	Focus(node HostNode)
	Blur(node HostNode)
	ScrollIntoView(node HostNode)
}

// HostHydrator is optionally implemented by Host drivers so hydration can patch
// SSR attributes that differ from the client render and report each mismatch.
// Without it, hydration re-applies every client attribute and reports nothing.
type HostHydrator interface {
	// Attrs returns the attributes currently set on an element.
	Attrs(node HostNode) map[string]string
	// HydrationMismatch receives a description of a difference hydration patched.
	HydrationMismatch(msg string)
}
