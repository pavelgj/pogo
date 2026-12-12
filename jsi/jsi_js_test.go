//go:build js && wasm

package jsi_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

// eval runs a JS expression; handy for setting up fixtures.
func eval(t *testing.T, src string) jsi.Value {
	t.Helper()
	return jsi.Global().Get("Function").New("return (" + src + ")").Invoke()
}

func TestValueOfConversions(t *testing.T) {
	type celsius float64
	type opts map[string]any
	toJSON := func(x any) string {
		return jsi.Global().Get("JSON").Call("stringify", x).String()
	}
	cases := []struct {
		in   any
		want string
	}{
		{nil, "null"},
		// One key per object: Go map order decides JS key order, and so the JSON.
		{jsi.Obj{"b": []string{"x"}}, `{"b":["x"]}`},
		{[]float64{1.5, 2}, `[1.5,2]`},
		{[]celsius{20}, `[20]`},
		{map[string]int{"n": 3}, `{"n":3}`},
		{opts{"nested": jsi.Obj{"ok": true}}, `{"nested":{"ok":true}}`},
		{[2]int{1, 2}, `[1,2]`},
		{[]jsi.Obj{{"k": "v"}}, `[{"k":"v"}]`},
	}
	for _, c := range cases {
		if got := toJSON(jsi.ValueOf(c.in)); got != c.want {
			t.Errorf("ValueOf(%#v) = %s, want %s", c.in, got, c.want)
		}
	}

	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "use jsi.Obj for structs") {
			t.Errorf("struct conversion: recovered %v", r)
		}
	}()
	jsi.ValueOf(struct{ A int }{1})
}

func TestCallNewAndProperties(t *testing.T) {
	cls := eval(t, `class Counter { constructor(n) { this.n = n } add(d) { this.n += d; return this.n } }`)
	obj := cls.New(5)
	if got := obj.Call("add", 2).Int(); got != 7 {
		t.Fatalf("add = %d", got)
	}
	if !obj.InstanceOf(cls) {
		t.Fatal("InstanceOf = false")
	}
	obj.Set("label", "hi")
	if obj.Get("label").String() != "hi" || obj.Get("missing").Type() != "undefined" {
		t.Fatal("Get/Set mismatch")
	}
	obj.Delete("label")
	if !obj.Get("label").IsUndefined() {
		t.Fatal("Delete did not remove property")
	}
	if jsi.Null().Type() != "null" || !jsi.Undefined().IsUndefined() || !(jsi.Value{}).IsUndefined() {
		t.Fatal("null/undefined helpers")
	}
}

func TestFuncRoundTrip(t *testing.T) {
	f := jsi.NewFunc(func(this jsi.Value, args []jsi.Value) any {
		return []int{args[0].Int() * 2, args[1].Len()}
	})
	defer f.Release()
	got := eval(t, `(f) => JSON.stringify(f(21, ["a", "b", "c"]))`).Invoke(f).String()
	if got != "[42,3]" {
		t.Fatalf("got %s", got)
	}
}

func TestTry(t *testing.T) {
	err := jsi.Try(func() { eval(t, `() => { throw new TypeError("boom") }`).Invoke() })
	var je *jsi.Error
	if !errors.As(err, &je) || err.Error() != "jsi: TypeError: boom" {
		t.Fatalf("err = %v", err)
	}
	err = jsi.Try(func() { eval(t, `() => { throw 3 }`).Invoke() })
	if err == nil || !strings.Contains(err.Error(), "number") {
		t.Fatalf("primitive throw: err = %v", err)
	}
	if err := jsi.Try(func() {}); err != nil {
		t.Fatalf("no throw: err = %v", err)
	}
}

func TestAwait(t *testing.T) {
	v, err := jsi.Await(eval(t, `new Promise(r => setTimeout(() => r("done"), 5))`))
	if err != nil || v.String() != "done" {
		t.Fatalf("resolve: %v %v", v, err)
	}
	v, err = jsi.Await(jsi.ValueOf(7))
	if err != nil || v.Int() != 7 {
		t.Fatalf("plain value: %v %v", v, err)
	}
	_, err = jsi.Await(eval(t, `Promise.reject(new Error("nope"))`))
	if err == nil || err.Error() != "jsi: Error: nope" {
		t.Fatalf("reject: %v", err)
	}
}

func TestImport(t *testing.T) {
	mod, err := jsi.Import("data:text/javascript,export default (a, b) => a + b; export const name = 'm';")
	if err != nil {
		t.Fatal(err)
	}
	if mod.Get("default").Invoke(2, 3).Int() != 5 || mod.Get("name").String() != "m" {
		t.Fatal("unexpected module exports")
	}
	if _, err := jsi.Import("data:text/javascript,syntax error here"); err == nil {
		t.Fatal("bad module: want error")
	}
}

func TestUseFuncLatestClosureAndRelease(t *testing.T) {
	comp := func(c *ui.Ctx, _ struct{}) ui.Node {
		count, setCount := c.UseState(0)
		inc := jsi.UseFunc(c, func(jsi.Value, []jsi.Value) any {
			setCount(count + 1) // reads count from the latest render
			return count + 1
		})
		jsi.Global().Set("__inc", inc)
		return ui.P(ui.Textf("count=%d", count))
	}
	s := uitest.Mount(ui.C(comp, struct{}{}))
	first := jsi.Global().Get("__inc")
	for i := 0; i < 3; i++ {
		jsi.Global().Call("__inc")
		s.Flush()
	}
	if s.Text() != "count=3" {
		t.Fatalf("text = %q", s.Text())
	}
	if !first.Equal(jsi.Global().Get("__inc")) {
		t.Fatal("UseFunc identity changed across renders")
	}
	s.Unmount()
	// wasm_exec turns calls to a released Func into a logged no-op returning undefined.
	if got := jsi.Global().Call("__inc"); !got.IsUndefined() {
		t.Fatalf("released Func returned %v, want undefined", got)
	}
}
