//go:build !(js && wasm)

package jsi

import "github.com/pavelgj/pogo/ui"

type jsValue = struct{}

const available = false

func domAvailable() bool { return false }

func unavailable(op string) {
	panic("jsi: " + op + " called outside browser WASM; JS interop belongs in effects, " +
		"event handlers or JS callbacks, which never run during SSR")
}

func global() Value         { unavailable("Global"); return Value{} }
func undefined() Value      { unavailable("Undefined"); return Value{} }
func null() Value           { unavailable("Null"); return Value{} }
func valueOf(any) Value     { unavailable("ValueOf"); return Value{} }
func node(*ui.DOMRef) Value { unavailable("Node"); return Value{} }

func (v Value) get(string) Value         { unavailable("Value.Get"); return v }
func (v Value) set(string, any)          { unavailable("Value.Set") }
func (v Value) del(string)               { unavailable("Value.Delete") }
func (v Value) index(int) Value          { unavailable("Value.Index"); return v }
func (v Value) setIndex(int, any)        { unavailable("Value.SetIndex") }
func (v Value) length() int              { unavailable("Value.Len"); return 0 }
func (v Value) call(string, []any) Value { unavailable("Value.Call"); return v }
func (v Value) invoke([]any) Value       { unavailable("Value.Invoke"); return v }
func (v Value) construct([]any) Value    { unavailable("Value.New"); return v }
func (v Value) str() string              { unavailable("Value.String"); return "" }
func (v Value) toInt() int               { unavailable("Value.Int"); return 0 }
func (v Value) toFloat() float64         { unavailable("Value.Float"); return 0 }
func (v Value) toBool() bool             { unavailable("Value.Bool"); return false }

// Off-browser the only Value that can exist is the zero Value (undefined), so these
// predicates answer for it instead of panicking. That keeps guards such as
// `if chart.Current.IsUndefined()` in effects safe under native uitest.
func (v Value) typeOf() string        { return "undefined" }
func (v Value) isUndefined() bool     { return true }
func (v Value) isNull() bool          { return false }
func (v Value) truthy() bool          { return false }
func (v Value) equal(Value) bool      { unavailable("Value.Equal"); return false }
func (v Value) instanceOf(Value) bool { unavailable("Value.InstanceOf"); return false }

func newFunc(func(Value, []Value) any) Func { unavailable("NewFunc"); return Func{} }
func await(Value) (Value, error)            { unavailable("Await"); return Value{}, nil }
func importModule(string) (Value, error)    { unavailable("Import"); return Value{}, nil }
func try(func()) error                      { unavailable("Try"); return nil }
