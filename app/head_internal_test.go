package app

import (
	"slices"
	"testing"
)

// The client side of headManager: entries arrive from effects in any order and
// rank by the sequence number taken at first render.
func TestHeadManagerLive(t *testing.T) {
	var applied []headKey
	m := &headManager{routeTitle: "Route", apply: func(k headKey) { applied = append(applied, k) }}
	theme := headKey{target: headHTML, name: "data-theme"}
	title := headKey{target: headTitle}
	tmpl := headKey{target: headTemplate}
	value := func() string {
		e, ok := m.top(theme)
		if !ok {
			return "<none>"
		}
		return e.value
	}

	layout, page := m.nextSeq(), m.nextSeq()
	// Child effects may run before the parent's; rank still follows render order.
	m.set(theme, headEntry{seq: page, value: "sepia"})
	m.set(theme, headEntry{seq: layout, value: "dark"})
	if got := value(); got != "sepia" {
		t.Fatalf("nested caller should win, got %q", got)
	}
	m.set(theme, headEntry{seq: page, value: ""}) // no opinion
	if got := value(); got != "dark" {
		t.Fatalf("empty value should fall through, got %q", got)
	}
	m.remove(theme, layout)
	if got := value(); got != "<none>" {
		t.Fatalf("got %q after removing all opinions", got)
	}

	if got := m.title(); got != "Route" {
		t.Fatalf("title = %q", got)
	}
	m.set(tmpl, headEntry{seq: layout, tmpl: func(s string) string { return s + " - site" }})
	m.set(title, headEntry{seq: page, value: "Custom"})
	if got := m.title(); got != "Custom - site" {
		t.Fatalf("title = %q", got)
	}
	m.remove(title, page)
	m.setRouteTitle("")
	if got := m.title(); got != "" {
		t.Fatalf("empty title must stay empty, got %q", got)
	}

	// Template changes re-apply the title.
	if !slices.Contains(applied, title) || slices.Contains(applied, tmpl) {
		t.Fatalf("applied = %v", applied)
	}
}
