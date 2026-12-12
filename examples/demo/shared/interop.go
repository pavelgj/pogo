package shared

import (
	"fmt"

	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
)

// InteropPage shows pogo/jsi driving third-party JS: a UMD chart library loaded with
// UseScript and called back into Go, and an ES module with a promise-based API.
func InteropPage(c *ui.Ctx, _ struct{}) ui.Node {
	points, setPoints := c.UseStateFunc([]float64{4, 9, 6, 12, 8, 15})
	picked, setPicked := c.UseState("Click a point on the chart.")

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("JS interop")),
		ui.P(ui.Class("muted"), ui.Text("Typed calls into third-party JavaScript with pogo/jsi.")),
		ui.Div(ui.Class("card"),
			ui.H2(ui.Text("UMD library + Go callback")),
			ui.C(Sparkline, SparklineProps{
				Points: points,
				OnPick: func(index int, value float64) {
					setPicked(fmt.Sprintf("Picked point %d with value %g.", index+1, value))
				},
			}),
			ui.P(ui.Data("testid", "picked"), ui.Text(picked)),
			ui.Button(
				ui.Class("btn"),
				ui.Data("testid", "add-point"),
				ui.OnClick(func() {
					setPoints(func(p []float64) []float64 {
						next := float64((len(p)*37)%17 + 3)
						return append(p[:len(p):len(p)], next) // copy so deps see a new slice
					})
				}),
				ui.Text("Add point"),
			),
		),
		ui.C(ModuleCard, 1234.5),
	)
}

// SparklineProps configures Sparkline.
type SparklineProps struct {
	Points []float64
	OnPick func(index int, value float64)
}

// Sparkline wraps the vendored Sparkline library (public/vendor/sparkline.js). This is
// the general recipe for any third-party widget:
//   - load the script with jsi.UseScript and wait for it in an effect;
//   - render an empty element and hand it over with jsi.Node; the library owns its children;
//   - pass Go callbacks with jsi.UseFunc;
//   - push prop changes into the live instance from a second effect.
func Sparkline(c *ui.Ctx, p SparklineProps) ui.Node {
	box := c.UseDOMRef()
	ready, loadErr := jsi.UseScript(c, "/public/vendor/sparkline.js")
	chart := c.UseRef(jsi.Value{})

	onPick := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		pt := args[0]
		p.OnPick(pt.Get("index").Int(), pt.Get("value").Float())
		return nil
	})

	c.UseEffect(func() func() {
		if !ready {
			return nil
		}
		chart.Current = jsi.Global().Get("Sparkline").New(jsi.Node(box), jsi.Obj{
			"data":   p.Points,
			"onPick": onPick,
		})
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
		return ui.P(ui.Class("error"), ui.Text(loadErr.Error()))
	}
	return ui.Div(ui.Class("sparkline"), ui.Data("testid", "sparkline"), ui.AttachRef(box))
}

// ModuleCard loads an ES module on demand and awaits its promise-based API.
func ModuleCard(c *ui.Ctx, amount float64) ui.Node {
	result, setResult := c.UseState("")
	busy, setBusy := c.UseState(false)

	format := func() {
		setBusy(true)
		// Import and Await block until JS settles, so they run on their own goroutine;
		// blocking inside an event handler would deadlock the WASM runtime.
		go func() {
			defer setBusy(false)
			mod, err := jsi.Import("/public/vendor/format.mjs")
			if err != nil {
				setResult(err.Error())
				return
			}
			formatted, err := jsi.Await(mod.Call("formatTotal", amount, "EUR"))
			if err != nil {
				setResult(err.Error())
				return
			}
			setResult(formatted.String())
		}()
	}

	// JS exceptions surface as *jsi.Error through jsi.Try instead of crashing the app.
	misuse := func() {
		err := jsi.Try(func() {
			jsi.Global().Get("Intl").Get("NumberFormat").New("en-US", jsi.Obj{"style": "currency"})
		})
		if err != nil {
			setResult(err.Error())
		}
	}

	return ui.Div(ui.Class("card"),
		ui.H2(ui.Text("ES module + promise")),
		ui.Div(ui.Class("row"),
			ui.Button(
				ui.Class("btn primary"),
				ui.Data("testid", "format"),
				ui.Disabled(busy),
				ui.OnClick(format),
				ui.Textf("Format %g as EUR", amount),
			),
			ui.Button(
				ui.Class("btn ghost"),
				ui.Data("testid", "misuse"),
				ui.OnClick(misuse),
				ui.Text("Trigger a JS exception"),
			),
		),
		ui.If(result != "", ui.P(ui.Data("testid", "module-result"), ui.Text(result))),
	)
}
