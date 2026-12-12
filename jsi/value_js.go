//go:build js && wasm

package jsi

import (
	"fmt"
	"reflect"
	"syscall/js"

	"github.com/pavelgj/pogo/ui"
)

type jsValue = js.Value

const available = true

// domState caches whether a DOM exists: 0 unknown, 1 yes, 2 no. WASM tests under
// Node have syscall/js but no document.
var domState int8

func domAvailable() bool {
	if domState == 0 {
		domState = 2
		if js.Global().Get("document").Type() == js.TypeObject {
			domState = 1
		}
	}
	return domState == 1
}

// FromJS wraps a syscall/js value, for mixing jsi with raw syscall/js code.
// Only available in js/wasm builds.
func FromJS(v js.Value) Value { return Value{v} }

// JS returns the underlying syscall/js value. Only available in js/wasm builds.
func (v Value) JS() js.Value { return v.v }

func global() Value       { return Value{js.Global()} }
func undefined() Value    { return Value{js.Undefined()} }
func null() Value         { return Value{js.Null()} }
func valueOf(x any) Value { return Value{js.ValueOf(toJS(x))} }

func node(ref *ui.DOMRef) Value {
	n, ok := ref.Node().(js.Value)
	if !ok {
		return undefined()
	}
	return Value{n}
}

func (v Value) get(name string) Value        { return Value{v.v.Get(name)} }
func (v Value) set(name string, x any)       { v.v.Set(name, toJS(x)) }
func (v Value) del(name string)              { v.v.Delete(name) }
func (v Value) index(i int) Value            { return Value{v.v.Index(i)} }
func (v Value) setIndex(i int, x any)        { v.v.SetIndex(i, toJS(x)) }
func (v Value) length() int                  { return v.v.Length() }
func (v Value) call(m string, a []any) Value { return Value{v.v.Call(m, toJSArgs(a)...)} }
func (v Value) invoke(a []any) Value         { return Value{v.v.Invoke(toJSArgs(a)...)} }
func (v Value) construct(a []any) Value      { return Value{v.v.New(toJSArgs(a)...)} }
func (v Value) str() string                  { return v.v.String() }
func (v Value) toInt() int                   { return v.v.Int() }
func (v Value) toFloat() float64             { return v.v.Float() }
func (v Value) toBool() bool                 { return v.v.Bool() }
func (v Value) typeOf() string               { return v.v.Type().String() }
func (v Value) isUndefined() bool            { return v.v.IsUndefined() }
func (v Value) isNull() bool                 { return v.v.IsNull() }
func (v Value) truthy() bool                 { return v.v.Truthy() }
func (v Value) equal(w Value) bool           { return v.v.Equal(w.v) }
func (v Value) instanceOf(t Value) bool      { return v.v.InstanceOf(t.v) }

func newFunc(fn func(this Value, args []Value) any) Func {
	jf := js.FuncOf(func(this js.Value, args []js.Value) any {
		wrapped := make([]Value, len(args))
		for i, a := range args {
			wrapped[i] = Value{a}
		}
		return toJS(fn(Value{this}, wrapped))
	})
	return Func{Value: Value{jf.Value}, release: jf.Release}
}

func await(promise Value) (Value, error) {
	type settled struct {
		v   js.Value
		err error
	}
	ch := make(chan settled, 1)
	onOK := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- settled{v: firstArg(args)}
		return nil
	})
	onErr := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- settled{err: &Error{Value: Value{firstArg(args)}}}
		return nil
	})
	defer onOK.Release()
	defer onErr.Release()
	// Promise.resolve also adopts thenables and plain values.
	js.Global().Get("Promise").Call("resolve", promise.v).Call("then", onOK, onErr)
	r := <-ch
	return Value{r.v}, r.err
}

var dynamicImport js.Value

func importModule(url string) (Value, error) {
	if err := checkScriptURL(url); err != nil {
		return undefined(), err
	}
	if dynamicImport.IsUndefined() {
		// pogo's boot script defines __pogoImport so CSP need not allow eval; the
		// Function fallback covers other hosts (Node tests, custom documents). Under a
		// strict CSP the fallback throws, which must not crash the app; the failure
		// isn't cached, so a later call retries.
		imp := js.Global().Get("__pogoImport")
		if imp.Type() != js.TypeFunction {
			if err := try(func() { imp = js.Global().Get("Function").New("u", "return import(u)") }); err != nil {
				return undefined(), fmt.Errorf("jsi: Import needs pogo's boot script (__pogoImport) or a CSP that allows eval: %w", err)
			}
		}
		dynamicImport = imp
	}
	var p js.Value
	if err := try(func() { p = dynamicImport.Invoke(url) }); err != nil {
		return undefined(), err
	}
	return await(Value{p})
}

func try(fn func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if je, ok := r.(js.Error); ok {
				err = &Error{Value: Value{je.Value}}
				return
			}
			panic(r)
		}
	}()
	fn()
	return nil
}

func firstArg(args []js.Value) js.Value {
	if len(args) == 0 {
		return js.Undefined()
	}
	return args[0]
}

func toJSArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = toJS(a)
	}
	return out
}

// toJS maps x onto the types syscall/js.ValueOf accepts. Common shapes are handled by
// the type switch; reflection covers named types and other slices and maps. Maps are
// built as JS objects here rather than by syscall/js, which assigns keys with a plain
// set and so lets a "__proto__" key replace the object's prototype.
func toJS(x any) any { return toJSDepth(x, 0) }

func toJSDepth(x any, depth int) any {
	if depth > maxDepth {
		panic(fmt.Sprintf("jsi: value nested more than %d levels deep (cyclic map or slice?)", maxDepth))
	}
	switch t := x.(type) {
	case nil, bool, string, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr, float32, float64, js.Value, js.Func:
		return t
	case Value:
		return t.v
	case Func:
		return t.v
	case map[string]any:
		o := newObject()
		for k, v := range t {
			setOwn(o, k, toJSDepth(v, depth+1))
		}
		return o
	case []any:
		s := make([]any, len(t))
		for i, v := range t {
			s[i] = toJSDepth(v, depth+1)
		}
		return s
	case []string:
		return sliceToJS(t)
	case []float64:
		return sliceToJS(t)
	case []int:
		return sliceToJS(t)
	case []bool:
		return sliceToJS(t)
	}
	return reflectToJS(reflect.ValueOf(x), depth)
}

func newObject() js.Value { return js.Global().Get("Object").New() }

// setOwn sets o[k] = v as an own data property. A plain set of "__proto__" would
// run the Object.prototype.__proto__ setter; defineProperty doesn't, matching what
// JSON.parse does with that key.
func setOwn(o js.Value, k string, v any) {
	if k != "__proto__" {
		o.Set(k, v)
		return
	}
	desc := newObject()
	desc.Set("value", v)
	desc.Set("writable", true)
	desc.Set("enumerable", true)
	desc.Set("configurable", true)
	js.Global().Get("Object").Call("defineProperty", o, k, desc)
}

func sliceToJS[T any](s []T) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func reflectToJS(rv reflect.Value, depth int) any {
	switch rv.Kind() {
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	case reflect.String:
		return rv.String()
	case reflect.Slice, reflect.Array:
		// A nil slice has Len 0, so it becomes [] like the fast-path types.
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = toJSDepth(rv.Index(i).Interface(), depth+1)
		}
		return out
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			break
		}
		o := newObject() // a nil map becomes {}
		iter := rv.MapRange()
		for iter.Next() {
			setOwn(o, iter.Key().String(), toJSDepth(iter.Value().Interface(), depth+1))
		}
		return o
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		return toJSDepth(rv.Elem().Interface(), depth+1)
	}
	panic(fmt.Sprintf("jsi: cannot convert %s to a JS value (use jsi.Obj for structs)", rv.Type()))
}
