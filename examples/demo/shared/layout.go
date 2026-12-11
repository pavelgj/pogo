package shared

import (
	"goui/app"
	"goui/ui"
)

// Layout wraps every page on both server (SSR) and client (hydration + navigation).
func Layout(c *ui.Ctx, page ui.Node) ui.Node {
	router := app.UseRouter(c)

	navLink := func(href, label string) ui.Node {
		active := router.Path == href
		return app.Link(href,
			ui.Class("nav-link"),
			ui.IfItem(active, ui.Class("active")),
			ui.Text(label),
		)
	}

	return ui.Div(ui.Class("shell"),
		ui.Header(ui.Class("topbar"),
			ui.Div(ui.Class("brand"), ui.Text("goui")),
			ui.Nav(ui.Class("nav"),
				navLink("/", "Home"),
				navLink("/todos", "Todos"),
				navLink("/about", "About"),
			),
			ui.If(router.Loading, ui.Span(ui.Class("badge"), ui.Text("Loading..."))),
		),
		ui.Main(ui.Class("content"), page),
		ui.Footer(ui.Class("footer"),
			ui.Small(ui.Text("100% Go full-stack SSR + WASM")),
		),
	)
}
