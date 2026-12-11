package shared

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

func AboutPage(c *ui.Ctx, props AboutProps) ui.Node {
	router := app.UseRouter(c)

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("About pogo")),
		ui.P(ui.Text("Every line of this app, server and client, is written in Go.")),
		ui.Div(ui.Class("card"),
			ui.P(ui.Textf("Server runtime: %s", props.GoVersion)),
			ui.P(ui.Textf("Current route: %s", router.Path)),
			ui.Button(
				ui.Class("btn"),
				ui.OnClick(func() { router.Navigate("/todos") }),
				ui.Text("Go to Todos programmatically"),
			),
		),
	)
}
