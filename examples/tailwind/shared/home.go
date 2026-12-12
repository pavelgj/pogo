package shared

import "github.com/pavelgj/pogo/ui"

// Class names are always written out in full, never assembled from pieces like
// "bg-"+color. The CDN build would cope (it styles whatever lands in the DOM), but
// the Tailwind CLI scans source files for literal class names, so this keeps the
// app portable between the two setups.

func HomePage(c *ui.Ctx, props HomeProps) ui.Node {
	return ui.Main(ui.Class("mx-auto max-w-3xl px-6 py-16 space-y-10"),
		ui.Header(ui.Class("space-y-2"),
			ui.H1(ui.Class("text-4xl font-bold tracking-tight"),
				ui.Text("pogo "),
				ui.Span(ui.Class("text-brand-500"), ui.Text("+ Tailwind")),
			),
			ui.P(ui.Class("text-slate-500 dark:text-slate-400"),
				ui.Text("Server-rendered in Go, hydrated in WASM, styled by the Tailwind CDN."),
			),
		),
		ui.C(Counter, 0),
		ui.C(PlanPicker, props.Plans),
	)
}

func Counter(c *ui.Ctx, initial int) ui.Node {
	count, setCount := c.UseState(initial)

	btn := "rounded-lg px-4 py-2 font-medium transition active:scale-95"
	return ui.Section(ui.Class(card, "flex items-center justify-between"),
		ui.Div(
			ui.P(ui.Class("text-sm uppercase tracking-wide text-slate-500"), ui.Text("Counter")),
			ui.P(ui.Class("text-5xl font-semibold tabular-nums"),
				// Negative values turn red: conditional classes are just Go.
				ui.IfItem(count < 0, ui.Class("text-red-500")),
				ui.Data("testid", "count"),
				ui.Textf("%d", count),
			),
		),
		ui.Div(ui.Class("flex gap-2"),
			ui.Button(ui.Class(btn, "bg-slate-200 hover:bg-slate-300 dark:bg-slate-700 dark:hover:bg-slate-600"),
				ui.Data("testid", "dec"),
				ui.OnClick(func() { setCount(count - 1) }),
				ui.Text("-1"),
			),
			ui.Button(ui.Class(btn, "bg-brand-500 text-white hover:bg-brand-600"),
				ui.Data("testid", "inc"),
				ui.OnClick(func() { setCount(count + 1) }),
				ui.Text("+1"),
			),
		),
	)
}

func PlanPicker(c *ui.Ctx, plans []Plan) ui.Node {
	selected, setSelected := c.UseState("")

	status := "Pick a plan."
	for _, p := range plans {
		if p.ID == selected {
			status = "Selected: " + p.Name
		}
	}

	return ui.Section(ui.Class("space-y-4"),
		ui.Div(ui.Class("grid gap-4 sm:grid-cols-3"),
			ui.Map(plans, func(p Plan, _ int) ui.Node {
				return ui.Button(ui.Key(p.ID),
					ui.Data("testid", "plan-"+p.ID),
					ui.Class(card, "text-left space-y-3 transition hover:-translate-y-0.5"),
					ui.IfItem(p.ID == selected, ui.Class("ring-2 ring-brand-500")),
					ui.OnClick(func() { setSelected(p.ID) }),
					ui.Div(ui.Class("flex items-baseline justify-between"),
						ui.H3(ui.Class("text-lg font-semibold"), ui.Text(p.Name)),
						ui.Span(ui.Class("text-2xl font-bold"), ui.Textf("$%d", p.Price)),
					),
					ui.Ul(ui.Class("list-disc pl-5 text-sm text-slate-600 dark:text-slate-300"),
						ui.Map(p.Features, func(f string, _ int) ui.Node { return ui.Li(ui.Text(f)) }),
					),
				)
			}),
		),
		ui.P(ui.Class("text-sm text-slate-500"), ui.Data("testid", "status"), ui.Text(status)),
	)
}

const card = "rounded-2xl border border-slate-200 bg-white p-6 shadow-sm dark:border-slate-800 dark:bg-slate-900"
