package ui

import (
	"sort"
	"strconv"
	"strings"
)

// hydrateAttrs makes the adopted SSR element's attributes match the client
// render. Text mismatches were always patched; attributes used to keep the
// server value silently, leaving the vdom and DOM out of sync for good.
func (rt *Runtime) hydrateAttrs(f *fiber, dom HostNode, el *Element) {
	h, ok := rt.host.(HostHydrator)
	if !ok {
		for _, a := range el.attrs {
			rt.host.SetAttr(dom, a.name, a.value)
		}
		return
	}
	have := h.Attrs(dom)
	// SSR renders textarea/select values as content or a selected <option>, not
	// as a value attribute (see renderSSR).
	formValue := el.tag == "textarea" || el.tag == "select"
	for _, a := range el.attrs {
		if formValue && a.name == "value" {
			continue
		}
		v, ok := have[a.name]
		if ok && v == a.value {
			continue
		}
		// value/checked are re-synced from props right after; the user may have
		// typed before hydration, so a difference there isn't a render bug.
		if !el.hasProp(a.name) {
			server := "(absent)"
			if ok {
				server = strconv.Quote(v)
			}
			rt.reportMismatch(h, f, a.name+": server "+server+", client "+strconv.Quote(a.value))
		}
		rt.host.SetAttr(dom, a.name, a.value)
	}
	var extra []string
	for name := range have {
		if _, ok := el.getAttr(name); ok || el.hasProp(name) {
			continue
		}
		if name == "selected" && el.tag == "option" {
			continue // added by SSR for the select's value
		}
		extra = append(extra, name)
	}
	sort.Strings(extra) // stable report order
	for _, name := range extra {
		rt.reportMismatch(h, f, name+": server "+strconv.Quote(have[name])+", client (absent)")
		rt.host.RemoveAttr(dom, name)
	}
}

func (rt *Runtime) reportMismatch(h HostHydrator, f *fiber, detail string) {
	h.HydrationMismatch("pogo: hydration mismatch at " + fiberPath(f) + ": " + detail)
}

// fiberPath describes an element by its nearest element ancestors, e.g.
// "nav > ul > li > a".
func fiberPath(f *fiber) string {
	var tags []string
	for cur := f; cur != nil && len(tags) < 5; cur = cur.parent {
		if cur.node.kind == KindElement {
			tags = append(tags, cur.node.el.tag)
		}
	}
	for i, j := 0, len(tags)-1; i < j; i, j = i+1, j-1 {
		tags[i], tags[j] = tags[j], tags[i]
	}
	return strings.Join(tags, " > ")
}
