//go:build !(js && wasm)

package jsi_test

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestUnavailableOffBrowser(t *testing.T) {
	if jsi.Available() {
		t.Fatal("Available() = true outside browser WASM")
	}
	ops := map[string]func(){
		"Global":  func() { jsi.Global() },
		"ValueOf": func() { jsi.ValueOf(1) },
		"Get":     func() { jsi.Value{}.Get("x") },
		"Call":    func() { jsi.Value{}.Call("x") },
		"NewFunc": func() { jsi.NewFunc(func(jsi.Value, []jsi.Value) any { return nil }) },
		"Await":   func() { _, _ = jsi.Await(jsi.Value{}) },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			defer func() {
				r := recover()
				msg, _ := r.(string)
				if !strings.Contains(msg, "outside browser WASM") {
					t.Fatalf("recovered %v, want an 'outside browser WASM' panic", r)
				}
			}()
			op()
		})
	}
}

func TestHooksAreSSRSafe(t *testing.T) {
	comp := func(c *ui.Ctx, _ struct{}) ui.Node {
		f := jsi.UseFunc(c, func(jsi.Value, []jsi.Value) any { return nil })
		f.Release() // inert Func: no-op
		loaded, err := jsi.UseScript(c, "/lib.js")
		if loaded || err != nil {
			t.Errorf("UseScript during SSR = (%v, %v), want (false, nil)", loaded, err)
		}
		return ui.Div(ui.Text("ok"))
	}
	if got := ui.RenderToString(ui.C(comp, struct{}{})); got != "<div>ok</div>" {
		t.Fatalf("got %q", got)
	}
}

// Native uitest runs effects, so the hooks must stay inert there too and the usual
// wrapper pattern (ready-gated effect, IsUndefined guard on the instance) must not panic.
func TestHooksAreInertUnderNativeUitest(t *testing.T) {
	comp := func(c *ui.Ctx, _ struct{}) ui.Node {
		count, setCount := c.UseState(0)
		f := jsi.UseFunc(c, func(jsi.Value, []jsi.Value) any { return nil })
		ready, err := jsi.UseScript(c, "/lib.js")
		inst := c.UseRef(jsi.Value{})
		c.UseEffect(func() func() {
			if !ready {
				return nil
			}
			inst.Current = jsi.Global().Get("Lib").New(f)
			return nil
		}, ready)
		c.UseEffect(func() func() {
			if !inst.Current.IsUndefined() {
				inst.Current.Call("update", count)
			}
			return nil
		}, count)
		return ui.Div(
			ui.P(ui.Data("testid", "state"), ui.Textf("%v %v %d", ready, err, count)),
			ui.Button(ui.Data("testid", "inc"), ui.OnClick(func() { setCount(count + 1) })),
		)
	}
	screen := uitest.Mount(ui.C(comp, struct{}{}))
	screen.ByTestID("inc").Click()
	if got := screen.ByTestID("state").Text(); got != "false <nil> 1" {
		t.Fatalf("state = %q", got)
	}
	screen.Unmount()
}
