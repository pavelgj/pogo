package ui

// Event represents a normalized DOM event passed to event handlers.
type Event struct {
	Type     string
	Value    string
	Checked  bool
	Key      string
	Button   int
	CtrlKey  bool
	MetaKey  bool
	ShiftKey bool
	AltKey   bool

	// Pointer coordinates for mouse and pointer events (zero otherwise).
	// Client is relative to the viewport. Offset is relative to the padding
	// edge of the event's target, which is the innermost element under the
	// pointer, not necessarily the element the handler is attached to.
	ClientX, ClientY float64
	OffsetX, OffsetY float64

	// TargetEditable is set on keyboard events whose target accepts typing
	// (input, textarea, select or contenteditable). UseHotkey uses it to
	// leave plain keys to text fields.
	TargetEditable bool

	preventDefault  func()
	stopPropagation func()
}

// NewEvent constructs an Event, primarily for custom Host drivers and tests.
func NewEvent(eventType, value string, checked bool, key string, preventDefault, stopPropagation func()) Event {
	return Event{
		Type:            eventType,
		Value:           value,
		Checked:         checked,
		Key:             key,
		preventDefault:  preventDefault,
		stopPropagation: stopPropagation,
	}
}

// PreventDefault cancels the browser's default action for the event.
func (e Event) PreventDefault() {
	if e.preventDefault != nil {
		e.preventDefault()
	}
}

// StopPropagation stops the event from bubbling up the DOM tree.
func (e Event) StopPropagation() {
	if e.stopPropagation != nil {
		e.stopPropagation()
	}
}

// HasModifier reports whether Ctrl, Meta (Cmd), Shift, or Alt was held during the event.
func (e Event) HasModifier() bool {
	return e.CtrlKey || e.MetaKey || e.ShiftKey || e.AltKey
}

// On attaches a handler for any DOM event name (e.g. "click", "input", "submit", "my-custom-event").
func On(event string, fn func(Event)) Item {
	return itemFunc(func(el *Element) {
		el.setEvent(event, fn)
	})
}

// OnClick attaches a click handler.
func OnClick(fn func()) Item {
	return On("click", func(Event) { fn() })
}

// OnClickEvent attaches a click handler that receives the Event.
func OnClickEvent(fn func(Event)) Item {
	return On("click", fn)
}

// OnInput attaches an input handler receiving the input's current string value.
func OnInput(fn func(value string)) Item {
	return On("input", func(e Event) { fn(e.Value) })
}

// OnChange attaches a change handler receiving the target's current string value.
func OnChange(fn func(value string)) Item {
	return On("change", func(e Event) { fn(e.Value) })
}

// OnCheck attaches a change handler for checkboxes receiving the checked state.
func OnCheck(fn func(checked bool)) Item {
	return On("change", func(e Event) { fn(e.Checked) })
}

// OnSubmit attaches a form submit handler and automatically prevents full-page reload.
func OnSubmit(fn func()) Item {
	return On("submit", func(e Event) {
		e.PreventDefault()
		fn()
	})
}

// OnSubmitEvent attaches a raw form submit handler without calling PreventDefault automatically.
func OnSubmitEvent(fn func(Event)) Item {
	return On("submit", fn)
}

// OnKeyDown attaches a keydown handler receiving the pressed key name (e.g. "Enter", "Escape").
func OnKeyDown(fn func(key string)) Item {
	return On("keydown", func(e Event) { fn(e.Key) })
}

// OnKeyDownEvent attaches a keydown handler that receives the Event, for
// handlers that need modifiers or PreventDefault (e.g. Cmd+K shortcuts).
func OnKeyDownEvent(fn func(Event)) Item {
	return On("keydown", fn)
}

// OnKeyUp attaches a keyup handler receiving the released key name.
func OnKeyUp(fn func(key string)) Item {
	return On("keyup", func(e Event) { fn(e.Key) })
}

// OnFocus attaches a focus handler.
func OnFocus(fn func()) Item {
	return On("focus", func(Event) { fn() })
}

// OnBlur attaches a blur handler.
func OnBlur(fn func()) Item {
	return On("blur", func(Event) { fn() })
}

// OnMouseEnter attaches a mouseenter handler.
func OnMouseEnter(fn func()) Item {
	return On("mouseenter", func(Event) { fn() })
}

// OnMouseLeave attaches a mouseleave handler.
func OnMouseLeave(fn func()) Item {
	return On("mouseleave", func(Event) { fn() })
}
