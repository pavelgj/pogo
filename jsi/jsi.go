// Package jsi is pogo's typed bridge to JavaScript for browser WASM code: calling
// third-party libraries, passing Go callbacks to them, awaiting promises and loading
// scripts or ES modules.
//
// The package builds on every platform so shared components need no build tags. Off
// the browser (SSR, tests, the server binary) every Value operation panics: effects and
// event handlers never run during SSR, so a panic there means interop code is running in
// the render path, which is a bug. The hooks (UseFunc, UseScript) are inert during SSR
// and native uitest (UseScript never reports loaded), and the zero Value answers
// IsUndefined, IsNull, Truthy and Type without panicking, so ready-gated effects and
// `if inst.IsUndefined()` guards are safe in native component tests.
//
//	func Chart(c *ui.Ctx, p ChartProps) ui.Node {
//		box := c.UseDOMRef()
//		ready, _ := jsi.UseScript(c, "/public/chart.js")
//		onPick := jsi.UseFunc(c, func(this jsi.Value, args []jsi.Value) any { ... })
//		c.UseEffect(func() func() {
//			if !ready {
//				return nil
//			}
//			chart := jsi.Global().Get("Chart").New(jsi.Node(box), jsi.Obj{"onPick": onPick})
//			return func() { chart.Call("destroy") }
//		}, ready)
//		return ui.Div(ui.AttachRef(box)) // leave it empty: the library owns its children
//	}
//
// Blocking calls (Await, Import) must run on their own goroutine. Effects, event handlers
// and JS callbacks all run inside a JS event-loop turn, and blocking there deadlocks the
// Go WASM runtime.
package jsi

import (
	"fmt"

	"github.com/pavelgj/pogo/ui"
)

// Value is a JS value. The zero Value is undefined in the browser; elsewhere it is an
// inert placeholder.
type Value struct {
	v jsValue // syscall/js.Value in browser WASM, struct{} elsewhere
}

// Obj is shorthand for a JS object literal. Values are converted like ValueOf.
type Obj = map[string]any

// Available reports whether JS interop is available (true only in browser WASM).
func Available() bool { return available }

// Global returns globalThis (window in the browser).
func Global() Value { return global() }

// Undefined returns the JS undefined value.
func Undefined() Value { return undefined() }

// Null returns the JS null value.
func Null() Value { return null() }

// ValueOf converts a Go value to JS. Supported: nil, bool, numbers, string, Value, Func,
// slices and arrays (to JS arrays) and maps with string keys (to plain objects), nested
// up to 1000 levels (32 under TinyGo, whose goroutine stacks are small); deeper or
// cyclic values panic. Structs are not converted; build an Obj instead. Nil slices and
// maps become [] and {} (not null as in encoding/json), which is what JS libraries
// expect for empty config. A "__proto__" map key becomes an ordinary property, as
// with JSON.parse, rather than replacing the object's prototype. Arguments to Call,
// New, Invoke and Set, and values returned from Funcs, go through the same conversion.
func ValueOf(x any) Value { return valueOf(x) }

// Node returns the DOM element a ui.DOMRef is attached to, or undefined when unmounted.
func Node(ref *ui.DOMRef) Value { return node(ref) }

// Get reads property name.
func (v Value) Get(name string) Value { return v.get(name) }

// Set writes property name.
func (v Value) Set(name string, x any) { v.set(name, x) }

// Delete removes property name.
func (v Value) Delete(name string) { v.del(name) }

// Index reads element i of an array-like value.
func (v Value) Index(i int) Value { return v.index(i) }

// SetIndex writes element i of an array-like value.
func (v Value) SetIndex(i int, x any) { v.setIndex(i, x) }

// Len returns the length property.
func (v Value) Len() int { return v.length() }

// Call invokes method m with v as this.
func (v Value) Call(m string, args ...any) Value { return v.call(m, args) }

// Invoke calls v as a function.
func (v Value) Invoke(args ...any) Value { return v.invoke(args) }

// New calls v as a constructor.
func (v Value) New(args ...any) Value { return v.construct(args) }

// String returns a JS string as-is; other types render like "<number: 3>".
func (v Value) String() string { return v.str() }

// Int returns a JS number truncated to int. Panics for non-numbers.
func (v Value) Int() int { return v.toInt() }

// Float returns a JS number. Panics for non-numbers.
func (v Value) Float() float64 { return v.toFloat() }

// Bool returns a JS boolean. Panics for non-booleans; see Truthy.
func (v Value) Bool() bool { return v.toBool() }

// Type returns the JS typeof result, except that null reports "null".
func (v Value) Type() string { return v.typeOf() }

// IsUndefined reports whether v is undefined.
func (v Value) IsUndefined() bool { return v.isUndefined() }

// IsNull reports whether v is null.
func (v Value) IsNull() bool { return v.isNull() }

// Truthy reports whether v is truthy in JS.
func (v Value) Truthy() bool { return v.truthy() }

// Equal reports JS strict equality (===).
func (v Value) Equal(w Value) bool { return v.equal(w) }

// InstanceOf reports whether v instanceof t.
func (v Value) InstanceOf(t Value) bool { return v.instanceOf(t) }

// Func is a Go function callable from JS. It embeds the JS function Value so it can be
// passed anywhere a Value is accepted. Funcs from NewFunc must be released; UseFunc
// releases automatically on unmount.
type Func struct {
	Value
	release func()
}

// NewFunc wraps fn so JS can call it. The return value is converted like ValueOf.
// Release it when done, or use UseFunc inside components. Panics if fn is nil.
func NewFunc(fn func(this Value, args []Value) any) Func {
	if fn == nil {
		panic("jsi: NewFunc called with a nil func")
	}
	return newFunc(fn)
}

// Release frees the JS wrapper. Later calls from JS do nothing and return undefined
// (wasm_exec logs "call to released function").
func (f Func) Release() {
	if f.release != nil {
		f.release()
	}
}

// Await blocks until promise settles and returns its value. Non-promise values resolve
// immediately; a rejection comes back as *Error. Call it from a goroutine you started,
// never directly in an effect, event handler or JS callback (that deadlocks the WASM
// runtime).
func Await(promise Value) (Value, error) { return await(promise) }

// Import loads an ES module with dynamic import() and returns its namespace object.
// Relative URLs resolve against the page. Blocks like Await. Empty, javascript:,
// vbscript: and data: URLs are refused with an error.
func Import(url string) (Value, error) { return importModule(url) }

// Try runs fn and returns a JS exception thrown inside it (by Call, New, Get, ...) as
// *Error. Go panics pass through untouched.
func Try(fn func()) error { return try(fn) }

// Error is a JS exception or promise rejection surfaced as a Go error.
type Error struct {
	Value Value
}

func (e *Error) Error() string {
	if e == nil {
		return "jsi: <nil>"
	}
	if !available {
		return "jsi: JavaScript error" // only constructed by hand off-browser (mocks)
	}
	v := e.Value
	if v.Type() != "object" {
		return "jsi: JavaScript error: " + v.String()
	}
	msg := v.Get("message")
	if msg.IsUndefined() {
		return "jsi: JavaScript error: " + v.String()
	}
	if name := v.Get("name"); name.Type() == "string" && name.String() != "" {
		return fmt.Sprintf("jsi: %s: %s", name.String(), msg.String())
	}
	return "jsi: " + msg.String()
}

// checkScriptURL rejects URLs UseScript and Import must not load: empty ones (which
// resolve to the page itself) and schemes that run inline code (javascript:,
// vbscript:, data:). It parses the scheme like a browser does: leading and trailing
// spaces and control characters are ignored, and tabs and newlines are dropped
// anywhere, so " java\tscript:" is still javascript:.
func checkScriptURL(u string) error {
	var scheme []byte
	seen := false
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c == '\t' || c == '\n' || c == '\r' || (!seen && c <= ' ') {
			continue
		}
		seen = true
		isLetter := (c|0x20) >= 'a' && (c|0x20) <= 'z'
		if c == ':' && len(scheme) > 0 {
			switch string(scheme) {
			case "javascript", "vbscript", "data":
				return fmt.Errorf("jsi: refusing to load %s: URL %q", scheme, u)
			}
			return nil
		}
		if !isLetter && (len(scheme) == 0 || !(c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return nil // no scheme: a relative URL
		}
		scheme = append(scheme, c|0x20)
	}
	if !seen {
		return fmt.Errorf("jsi: empty script URL")
	}
	return nil
}
