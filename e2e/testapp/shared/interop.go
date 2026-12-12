package shared

import (
	"fmt"
	"slices"

	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
)

// InteropPage drives vendored JS through pogo/jsi: a UMD widget with a Go callback, an
// ES module with a promise API, and a JS exception caught by jsi.Try.
func InteropPage(c *ui.Ctx, _ struct{}) ui.Node {
	points, setPoints := c.UseStateFunc([]float64{4, 9, 6, 12, 8, 15})
	picked, setPicked := c.UseState("")
	result, setResult := c.UseState("")

	format := func() {
		// Import and Await block until JS settles, so they must not run on the event
		// handler's goroutine.
		go func() {
			mod, err := jsi.Import("/public/vendor/format.mjs")
			if err != nil {
				setResult("import error: " + err.Error())
				return
			}
			out, err := jsi.Await(mod.Call("formatTotal", 1234.5, "EUR"))
			if err != nil {
				setResult("await error: " + err.Error())
				return
			}
			setResult(out.String())
		}()
	}

	misuse := func() {
		err := jsi.Try(func() {
			jsi.Global().Get("Intl").Get("NumberFormat").New("en-US", jsi.Obj{"style": "currency"})
		})
		setResult(fmt.Sprint(err))
	}
	pinCheck, setPinCheck := c.UseState(false)

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Interop")),
		ui.C(Sparkline, SparklineProps{
			Points: points,
			OnPick: func(i int, v float64) { setPicked(fmt.Sprintf("idx=%d val=%g", i, v)) },
		}),
		ui.P(ui.Data("testid", "picked"), ui.Text(picked)),
		ui.Button(ui.Data("testid", "add-point"), ui.OnClick(func() {
			setPoints(func(p []float64) []float64 { return append(slices.Clone(p), 10) })
		}), ui.Text("Add point")),
		ui.Button(ui.Data("testid", "format"), ui.OnClick(format), ui.Text("Format")),
		ui.Button(ui.Data("testid", "misuse"), ui.OnClick(misuse), ui.Text("Misuse")),
		ui.P(ui.Data("testid", "module-result"), ui.Text(result)),
		ui.Button(ui.Data("testid", "pin-check"), ui.OnClick(func() { setPinCheck(true) }), ui.Text("Pinned load")),
		ui.If(pinCheck, ui.C(PinnedScriptCheck, struct{}{})),
	)
}

// PinnedScriptCheck asks for sparkline.js with an SRI hash after Sparkline already
// loaded it without one. UseScript shares one tag per src, so instead of claiming the
// script is verified it returns an error.
func PinnedScriptCheck(c *ui.Ctx, _ struct{}) ui.Node {
	ready, err := jsi.UseScript(c, "/public/vendor/sparkline.js", jsi.ScriptOptions{
		Integrity: "sha384-oqVuAfXRKap7fdgcCY5uykM6+R9GqQ8K/uxy9rx7HNQlGYl1kPzQho1wx4JwY8wC",
	})
	status := fmt.Sprintf("ready=%t", ready)
	if err != nil {
		status = err.Error()
	}
	return ui.P(ui.Data("testid", "pinned-result"), ui.Text(status))
}

type SparklineProps struct {
	Points []float64
	OnPick func(index int, value float64)
}

// Sparkline wraps public/vendor/sparkline.js: the library owns the element's children,
// Go owns its lifecycle (create on load, setData on prop change, destroy on unmount).
func Sparkline(c *ui.Ctx, p SparklineProps) ui.Node {
	box := c.UseDOMRef()
	ready, loadErr := jsi.UseScript(c, "/public/vendor/sparkline.js")
	chart := c.UseRef(jsi.Value{})

	onPick := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		p.OnPick(args[0].Get("index").Int(), args[0].Get("value").Float())
		return nil
	})

	c.UseEffect(func() func() {
		if !ready {
			return nil
		}
		chart.Current = jsi.Global().Get("Sparkline").New(jsi.Node(box), jsi.Obj{"data": p.Points, "onPick": onPick})
		return func() {
			chart.Current.Call("destroy")
			chart.Current = jsi.Value{}
		}
	}, ready)

	c.UseEffect(func() func() {
		if !chart.Current.IsUndefined() {
			chart.Current.Call("setData", p.Points)
		}
		return nil
	}, p.Points)

	if loadErr != nil {
		return ui.P(ui.Data("testid", "sparkline-error"), ui.Text(loadErr.Error()))
	}
	return ui.Div(ui.Data("testid", "sparkline"), ui.AttachRef(box))
}
