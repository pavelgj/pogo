package shared

import (
	"fmt"
	"strings"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

// Layout wraps every page on both server (SSR) and client (hydration + navigation).
func Layout(c *ui.Ctx, page ui.Node) ui.Node {
	router := app.UseRouter(c)
	site := app.UseAppData(c, SiteData)

	navLink := func(href, label string) ui.Node {
		active := router.Path == href || (href != "/" && strings.HasPrefix(router.Path, href+"/"))
		return app.Link(href,
			ui.Class("nav-link"),
			ui.IfItem(active, ui.Class("active")),
			ui.Text(label),
		)
	}

	return ui.Div(ui.Class("shell"),
		ui.Header(ui.Class("topbar"),
			ui.Div(ui.Class("brand"),
				ui.Svg(ui.ViewBox("0 0 24 24"), ui.Width("20"), ui.Height("20"), ui.Fill("none"), ui.Stroke("currentColor"), ui.StrokeWidth("2"),
					ui.Path(ui.D("M12 2L2 7l10 5 10-5-10-5z")),
					ui.Path(ui.D("M2 17l10 5 10-5")),
					ui.Path(ui.D("M2 12l10 5 10-5")),
				),
				ui.Span(ui.Text("pogo")),
			),
			ui.Nav(ui.Class("nav"),
				navLink("/", "Home"),
				navLink("/todos", fmt.Sprintf("Todos (%d)", site.OpenTodos)),
				navLink("/interop", "Interop"),
				navLink("/about", "About"),
			),
			ui.If(router.Loading, ui.Span(ui.Class("badge"), ui.Text("Loading..."))),
		),
		ui.Main(ui.Class("content"),
			ui.ErrorBoundary(func(err any) ui.Node {
				return ui.Div(ui.Class("card error"),
					ui.H2(ui.Text("Component Error")),
					ui.P(ui.Textf("%v", err)),
				)
			}, page),
		),
		ui.Footer(ui.Class("footer"),
			ui.Small(ui.Text("100% Go full-stack SSR + WASM")),
		),
	)
}

// NotFoundPage is rendered for unmatched routes and loaders returning app.NotFound().
func NotFoundPage(c *ui.Ctx, path string) ui.Node {
	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("404 - Not Found")),
		ui.P(ui.Class("muted"), ui.Textf("No page matched %q.", path)),
		app.Link("/", ui.Class("btn"), ui.Text("Back to Home")),
	)
}
