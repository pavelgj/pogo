//go:build js && wasm

package jsi_test

import (
	"errors"
	"fmt"
	"path/filepath"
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
	// Node can't import blob: URLs and data: is refused, so use file fixtures. The cwd
	// comes from Node because TinyGo's os.Getwd doesn't see it.
	wd := jsi.Global().Get("process").Call("cwd").String()
	fixture := func(name string) string { return "file://" + filepath.ToSlash(filepath.Join(wd, "testdata", name)) }

	mod, err := jsi.Import(fixture("mod.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	if mod.Get("default").Invoke(2, 3).Int() != 5 || mod.Get("name").String() != "m" {
		t.Fatal("unexpected module exports")
	}
	if _, err := jsi.Import(fixture("bad.mjs")); err == nil {
		t.Fatal("bad module: want error")
	}
	for _, u := range []string{"", "data:text/javascript,export default 1", " javascript:1"} {
		if _, err := jsi.Import(u); err == nil || !strings.HasPrefix(err.Error(), "jsi: ") {
			t.Errorf("Import(%q) = %v, want refusal", u, err)
		}
	}
}

func TestValueOfNilAndProto(t *testing.T) {
	type floats []float64
	type opts map[string]any
	toJSON := func(x any) string {
		return jsi.Global().Get("JSON").Call("stringify", x).String()
	}
	cases := []struct {
		in   any
		want string
	}{
		{[]int64(nil), `[]`},
		{[]string(nil), `[]`},
		{floats(nil), `[]`},
		{jsi.Obj(nil), `{}`},
		{opts(nil), `{}`},
		{map[string]int(nil), `{}`},
		{jsi.Obj{"d": []float64(nil)}, `{"d":[]}`},
	}
	for _, c := range cases {
		if got := toJSON(jsi.ValueOf(c.in)); got != c.want {
			t.Errorf("ValueOf(%#v) = %s, want %s", c.in, got, c.want)
		}
	}

	// "__proto__" must become an own data property, not swap the prototype.
	check := eval(t, `(o) => Object.getPrototypeOf(o) === Object.prototype && Object.hasOwn(o, "__proto__") && o.__proto__ !== Object.prototype`)
	for _, in := range []any{
		jsi.Obj{"__proto__": jsi.Obj{"x": 1}},
		opts{"__proto__": jsi.Obj{"x": 1}},
		map[string]int{"__proto__": 1},
	} {
		if !check.Invoke(jsi.ValueOf(in)).Bool() {
			t.Errorf("ValueOf(%#v): __proto__ not stored as an own property", in)
		}
	}
}

func TestValueOfCyclePanics(t *testing.T) {
	type opts map[string]any // goes through reflection, which uses more stack per level
	m := map[string]any{}
	m["self"] = m
	o := opts{}
	o["self"] = o
	s := []any{nil}
	s[0] = s
	for name, in := range map[string]any{"map": m, "named map": o, "slice": s} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); !strings.Contains(fmt.Sprint(r), "nested more than") {
					t.Fatalf("recovered %v, want a depth panic", r)
				}
			}()
			jsi.ValueOf(in)
		})
	}
}

func TestErrorString(t *testing.T) {
	if got := (*jsi.Error)(nil).Error(); got != "jsi: <nil>" {
		t.Errorf("nil Error = %q", got)
	}
	cases := map[string]string{
		`{name: null, message: "m"}`: "jsi: m",
		`{name: 7, message: "m"}`:    "jsi: m",
		`{name: "", message: "m"}`:   "jsi: m",
		`{name: "E", message: "m"}`:  "jsi: E: m",
		`Object.create(null)`:        "jsi: JavaScript error: <object>",
		`"plain"`:                    "jsi: JavaScript error: plain",
	}
	for src, want := range cases {
		if got := (&jsi.Error{Value: eval(t, src)}).Error(); got != want {
			t.Errorf("Error(%s) = %q, want %q", src, got, want)
		}
	}
}

// WASM tests run under Node, which has no DOM: UseScript must stay inert there
// instead of panicking on document.
func TestUseScriptWithoutDOM(t *testing.T) {
	comp := func(c *ui.Ctx, _ struct{}) ui.Node {
		ready, err := jsi.UseScript(c, "/lib.js", jsi.ScriptOptions{Integrity: "sha384-x"})
		_, badErr := jsi.UseScript(c, "javascript:alert(1)")
		return ui.P(ui.Textf("%v %v %v", ready, err, badErr != nil))
	}
	s := uitest.Mount(ui.C(comp, struct{}{}))
	s.Flush()
	if got := s.Text(); got != "false <nil> true" {
		t.Fatalf("text = %q", got)
	}
	s.Unmount()
}

func TestNilFuncPanics(t *testing.T) {
	defer func() {
		if r := recover(); !strings.Contains(fmt.Sprint(r), "nil func") {
			t.Fatalf("recovered %v, want a 'nil func' panic", r)
		}
	}()
	jsi.NewFunc(nil)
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
