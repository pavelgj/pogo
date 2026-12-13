package app

import (
	"fmt"
	"slices"

	"github.com/pavelgj/pogo/internal/docattr"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

// UseRootAttr sets an attribute on <html> while the calling component is mounted,
// e.g. a theme read from app data:
//
//	prefs := app.UseAppData(c, PrefsData)
//	app.UseRootAttr(c, "data-theme", prefs.Theme)
//
// When several mounted components set the same attribute, the innermost (most
// recently mounted) one wins, and unmounting it restores the next one; with none
// left, the Document's own value comes back (or the attribute is removed if the
// Document didn't set it), even on a page that was loaded with the override. The
// value replaces the attribute; nothing is merged, class included. An empty
// value means "no opinion", so the hook can be called unconditionally:
//
//	app.UseRootAttr(c, "data-theme", preview) // "" until the user picks a preview
//
// On the server the value lands in the SSR <html> through DocumentParts.HTMLAttrs.
// name follows ui.Attr's rules (no inline on* handlers).
func UseRootAttr(c *ui.Ctx, name, value string) {
	useDocAttr(c, headHTML, name, value)
}

// UseBodyAttr is UseRootAttr for <body>. Since values replace rather than merge,
// prefer a data attribute for page state, so the Document's class stays intact:
//
//	app.UseBodyAttr(c, "data-modal", "open") // CSS: body[data-modal=open] { overflow: hidden }
func UseBodyAttr(c *ui.Ctx, name, value string) {
	useDocAttr(c, headBody, name, value)
}

func useDocAttr(c *ui.Ctx, target headTarget, name, value string) {
	_ = ui.Attr(name, value) // same name validation as ui.Attr; panics on on* handlers
	useHeadEntry(c, headKey{target: target, name: name}, headEntry{value: value}, false)
}

// UseTitle overrides the document title while the calling component is mounted.
// The innermost caller wins; "" leaves the route title (DefineRoute, Head.Title) in
// place, so conditional titles don't need a conditional hook call:
//
//	title := ""
//	if unsaved {
//		title = "Editing " + doc.Name
//	}
//	app.UseTitle(c, title)
//
// A UseTitleTemplate still applies on top. SSR renders the result into <title>.
func UseTitle(c *ui.Ctx, title string) {
	useHeadEntry(c, headKey{target: headTitle}, headEntry{value: title}, false)
}

// UseTitleTemplate formats every title (route titles, UseTitle overrides, error
// pages) while the calling component is mounted, typically from Layout:
//
//	alerts := app.UseAppData(c, AlertsData)
//	app.UseTitleTemplate(c, func(title string) string {
//		if alerts.Open > 0 {
//			title = fmt.Sprintf("(%d) %s", alerts.Open, title)
//		}
//		return title + " - macadmin"
//	})
//
// fn may close over render state; it is re-applied after every render of the
// caller. Templates don't nest: the innermost one wins. An empty title stays empty.
func UseTitleTemplate(c *ui.Ctx, fn func(title string) string) {
	useHeadEntry(c, headKey{target: headTemplate}, headEntry{tmpl: fn}, true)
}

// useHeadEntry registers e under k for the caller's lifetime. On the server entries
// are recorded during render, whose parent-before-child order is the priority
// order. On the client they are set from effects (so hydration and uncommitted
// renders don't touch the document), keyed by a sequence number taken at first
// render, so a later-mounted or nested caller outranks the ones before it.
func useHeadEntry(c *ui.Ctx, k headKey, e headEntry, always bool) {
	m := c.UseContext(headContext)
	e.seq = c.UseMemo(m.nextSeq)
	if m != nil && !m.live() {
		m.set(k, e)
	}
	effect := func() func() {
		if m == nil || !m.live() {
			return nil
		}
		m.set(k, e)
		return func() { m.remove(k, e.seq) }
	}
	// Templates are closures over render state, so they re-apply every render.
	if always {
		c.UseEffectAlways(effect)
	} else {
		c.UseEffect(effect, k.name, e.value)
	}
}

type headTarget uint8

const (
	headTitle headTarget = iota
	headTemplate
	headHTML
	headBody
)

// headKey is one managed slot: the title, the title template, or an attribute
// (name) on <html> or <body>.
type headKey struct {
	target headTarget
	name   string
}

type headEntry struct {
	seq   uint64
	value string
	tmpl  func(string) string
}

// set reports whether e has an opinion; empty entries stay registered (to keep
// their rank) but are skipped when resolving.
func (e headEntry) set() bool { return e.value != "" || e.tmpl != nil }

// headManager resolves UseRootAttr, UseBodyAttr, UseTitle and UseTitleTemplate
// calls. The server makes one per request and reads it after rendering the page;
// the browser Client keeps one for the page's lifetime and applies every change to
// the live document. Not locked: both sides use it from one goroutine at a time.
type headManager struct {
	seq     uint64
	entries map[headKey][]headEntry // sorted by seq
	// routeTitle is the title the route (or error page) asked for, before
	// UseTitle overrides and the template.
	routeTitle string
	// apply pushes a changed key to the live document. nil on the server.
	apply func(headKey)
}

// headContext carries the request's (server) or page's (client) headManager. Its
// default is nil, so the hooks are no-ops in uitest and plain ui.RenderToString.
var headContext = ui.NewContext[*headManager](nil)

func (m *headManager) live() bool { return m.apply != nil }

func (m *headManager) nextSeq() uint64 {
	if m == nil {
		return 0
	}
	m.seq++
	return m.seq
}

func (m *headManager) set(k headKey, e headEntry) {
	if m.entries == nil {
		m.entries = map[headKey][]headEntry{}
	}
	list := m.entries[k]
	i, found := slices.BinarySearchFunc(list, e.seq, func(x headEntry, seq uint64) int {
		return compareUint(x.seq, seq)
	})
	if found {
		list[i] = e
	} else {
		list = slices.Insert(list, i, e)
	}
	m.entries[k] = list
	m.changed(k)
}

func (m *headManager) remove(k headKey, seq uint64) {
	list := m.entries[k]
	i := slices.IndexFunc(list, func(x headEntry) bool { return x.seq == seq })
	if i < 0 {
		return
	}
	m.entries[k] = slices.Delete(list, i, i+1)
	m.changed(k)
}

func (m *headManager) setRouteTitle(title string) {
	m.routeTitle = title
	m.changed(headKey{target: headTitle})
}

func (m *headManager) changed(k headKey) {
	if m.apply == nil {
		return
	}
	if k.target == headTemplate {
		k = headKey{target: headTitle}
	}
	m.apply(k)
}

// top returns the highest-ranked entry with an opinion.
func (m *headManager) top(k headKey) (headEntry, bool) {
	list := m.entries[k]
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].set() {
			return list[i], true
		}
	}
	return headEntry{}, false
}

// title resolves the document title: the route title, overridden by UseTitle,
// formatted by UseTitleTemplate.
func (m *headManager) title() string {
	t := m.routeTitle
	if e, ok := m.top(headKey{target: headTitle}); ok {
		t = e.value
	}
	if e, ok := m.top(headKey{target: headTemplate}); ok && t != "" {
		t = e.tmpl(t)
	}
	return t
}

// attrs returns the resolved attributes for <html> or <body>, sorted by name.
func (m *headManager) attrs(target headTarget) ui.Item {
	var names []string
	for k := range m.entries {
		if k.target == target {
			names = append(names, k.name)
		}
	}
	slices.Sort(names)
	var set, values []string
	for _, name := range names {
		if e, ok := m.top(headKey{target: target, name: name}); ok {
			set = append(set, name)
			values = append(values, e.value)
		}
	}
	if len(set) == 0 {
		return ui.Items()
	}
	// The values these replace (the Document's own, or nil) go in headBaseAttr,
	// so the client restores them, not the SSR override, once the setter unmounts.
	item := docattr.Override(set, values, func(prior []*string) (string, string) {
		base := make(map[string]*string, len(set))
		for i, name := range set {
			base[name] = prior[i]
		}
		b, err := wire.Marshal(base)
		if err != nil {
			return "", ""
		}
		return headBaseAttr, string(b)
	})
	return item.(ui.Item)
}

// headBaseAttr carries {name: value-or-null} for the <html>/<body> attributes
// SSR overrode. The client reads it into origAttrs and removes it.
const headBaseAttr = "data-pogo-base"

func compareUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// appDataSetterContext is provided by the browser Client; nil elsewhere.
var appDataSetterContext = ui.NewContext[func(name string, raw wire.RawMessage)](nil)

// UseSetAppData returns a setter that replaces spec's value on the client, so
// every app.UseAppData(c, spec) re-renders with it, without a server round trip:
//
//	setPrefs := app.UseSetAppData(c, PrefsData)
//	save := rpc.UseMutation(c, SavePrefsRPC)
//	save.Run(next, setPrefs) // the RPC persists, the setter updates the UI
//
// The client holds the value until the next payload from the server for this
// spec (any non-shallow navigation, router.Reload, back/forward), which replaces
// it with whatever HandleAppData's loader returns. So persist the change on the
// server too (cookie, database), or the next navigation reverts it. A navigation
// already in flight when the setter runs keeps the client's value.
//
// On the server and in uitest the setter is a no-op; tests provide values with
// spec.Provide.
func UseSetAppData[T any](c *ui.Ctx, spec AppDataSpec[T]) func(T) {
	set := c.UseContext(appDataSetterContext)
	return func(v T) {
		if set == nil {
			return
		}
		raw, err := wire.Marshal(v)
		if err != nil {
			panic(fmt.Sprintf("pogo: UseSetAppData(%q): %v", spec.name, err))
		}
		set(spec.name, raw)
	}
}
