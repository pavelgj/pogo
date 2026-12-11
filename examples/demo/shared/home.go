package shared

import (
	"github.com/pavelgj/pogo/ui"
)

func HomePage(c *ui.Ctx, props HomeProps) ui.Node {
	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Full-stack Go UI")),
		ui.P(ui.Class("muted"),
			ui.Textf("Rendered on the server at %s, hydrated in WASM.", props.ServerTime),
		),
		ui.C(Counter, props.InitialCount),
	)
}

func Counter(c *ui.Ctx, initial int) ui.Node {
	count, setCount := c.UseState(initial)
	step, setStep := c.UseState(1)

	doubled := c.UseMemo(func() int {
		return count * 2
	}, count)

	c.UseEffect(func() func() {
		// Runs on mount and whenever count changes (browser only; skipped in SSR).
		return nil
	}, count)

	return ui.Div(ui.Class("card"),
		ui.H2(ui.Textf("Count: %d", count)),
		ui.P(ui.Class("muted"), ui.Textf("Doubled (memo): %d", doubled)),
		ui.Div(ui.Class("row"),
			ui.Button(
				ui.Class("btn"),
				ui.Data("testid", "dec"),
				ui.OnClick(func() { setCount(count - step) }),
				ui.Textf("-%d", step),
			),
			ui.Button(
				ui.Class("btn primary"),
				ui.Data("testid", "inc"),
				ui.OnClick(func() { setCount(count + step) }),
				ui.Textf("+%d", step),
			),
			ui.Button(
				ui.Class("btn ghost"),
				ui.Data("testid", "reset"),
				ui.OnClick(func() { setCount(initial) }),
				ui.Text("Reset"),
			),
		),
		ui.Div(ui.Class("row muted"),
			ui.Span(ui.Text("Step:")),
			ui.Button(ui.Class("chip"), ui.OnClick(func() { setStep(1) }), ui.Text("1")),
			ui.Button(ui.Class("chip"), ui.OnClick(func() { setStep(5) }), ui.Text("5")),
			ui.Button(ui.Class("chip"), ui.OnClick(func() { setStep(10) }), ui.Text("10")),
		),
	)
}
