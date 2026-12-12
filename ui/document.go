package ui

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// UseDocumentEvent listens for event on the document while the component is
// mounted, e.g. for global shortcuts or closing a popover on outside clicks.
// The latest fn is always called, so closures over current state are fine.
// Bubbling events that an element handler stopped (StopPropagation) don't
// reach it, as in the browser. Skipped during SSR and on hosts without
// HostDocument.
//
//	c.UseDocumentEvent("keydown", func(e ui.Event) {
//		if e.Key == "Escape" {
//			setOpen(false)
//		}
//	})
func (c *Ctx) UseDocumentEvent(event string, fn func(Event)) {
	latest := c.useLatestEvent(fn)
	rt := c.rt // nil during SSR, where effects don't run
	c.UseEffect(func() func() {
		d, ok := rt.host.(HostDocument)
		if !ok {
			return nil
		}
		return d.AddDocumentListener(event, latest.call)
	}, event)
}

// UseHotkey calls fn when combo is pressed anywhere on the page and prevents
// the browser's default action for it:
//
//	c.UseHotkey("mod+k", func() { setPaletteOpen(true) })
//	c.UseHotkey("?", func() { setHelpOpen(true) })
//
// A combo is "+"-separated modifiers followed by a key. Modifiers are ctrl,
// meta (or cmd), alt (or option), shift, and mod, which is Cmd on Apple
// keyboards and Ctrl elsewhere. The key is compared case-insensitively with
// Event.Key ("k", "escape" or "esc", "enter", "arrowdown", "space", "?").
// Modifiers must match exactly, except that Shift is ignored for symbol keys
// it produces, so "?" works without spelling out "shift+?".
//
// While the user is typing (Event.TargetEditable) only combos with ctrl,
// meta, alt or mod fire, so plain-letter shortcuts don't eat keystrokes.
func (c *Ctx) UseHotkey(combo string, fn func()) {
	hk := parseHotkey(combo)
	rt := c.rt // nil during SSR, where the listener never fires
	c.UseDocumentEvent("keydown", func(e Event) {
		d, _ := rt.host.(HostDocument)
		if hk.matches(e, d != nil && d.AppleKeyboard()) {
			e.PreventDefault()
			fn()
		}
	})
}

type hotkey struct {
	key                  string // lowercase Event.Key
	ctrl, meta, alt, mod bool
	shift                bool
	shiftImplied         bool // single symbol key: Shift may be needed to type it
	hasCommandModifier   bool
}

func parseHotkey(combo string) hotkey {
	var hk hotkey
	parts := strings.Split(strings.ToLower(strings.TrimSpace(combo)), "+")
	// A trailing empty part means the key itself is "+" (e.g. "ctrl++").
	if n := len(parts); n >= 2 && parts[n-1] == "" && parts[n-2] == "" {
		parts = append(parts[:n-2], "+")
	}
	for i, p := range parts {
		if i == len(parts)-1 {
			hk.key = normalizeKey(p)
			break
		}
		switch p {
		case "ctrl", "control":
			hk.ctrl = true
		case "meta", "cmd", "command":
			hk.meta = true
		case "alt", "option":
			hk.alt = true
		case "shift":
			hk.shift = true
		case "mod":
			hk.mod = true
		}
	}
	if r, size := utf8.DecodeRuneInString(hk.key); size == len(hk.key) && size > 0 {
		hk.shiftImplied = !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' '
	}
	hk.hasCommandModifier = hk.ctrl || hk.meta || hk.alt || hk.mod
	return hk
}

func normalizeKey(k string) string {
	switch k {
	case "esc":
		return "escape"
	case "space", "spacebar":
		return " "
	case "up", "down", "left", "right":
		return "arrow" + k
	case "del":
		return "delete"
	}
	return k
}

func (hk hotkey) matches(e Event, apple bool) bool {
	if hk.key == "" || strings.ToLower(e.Key) != hk.key {
		return false
	}
	if e.TargetEditable && !hk.hasCommandModifier {
		return false
	}
	wantCtrl, wantMeta := hk.ctrl, hk.meta
	if hk.mod {
		if apple {
			wantMeta = true
		} else {
			wantCtrl = true
		}
	}
	if e.CtrlKey != wantCtrl || e.MetaKey != wantMeta || e.AltKey != hk.alt {
		return false
	}
	if !hk.shiftImplied && e.ShiftKey != hk.shift {
		return false
	}
	return true
}

// latestEvent is latestFunc for event handlers. Document listeners may fire
// from another goroutine in tests, hence the mutex.
type latestEvent struct {
	mu sync.Mutex
	fn func(Event)
}

func (l *latestEvent) call(e Event) {
	l.mu.Lock()
	fn := l.fn
	l.mu.Unlock()
	if fn != nil {
		fn(e)
	}
}

func (c *Ctx) useLatestEvent(fn func(Event)) *latestEvent {
	l := c.UseRef[*latestEvent](nil)
	if l.Current == nil {
		l.Current = &latestEvent{}
	}
	l.Current.mu.Lock()
	l.Current.fn = fn
	l.Current.mu.Unlock()
	return l.Current
}
