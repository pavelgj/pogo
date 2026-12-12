package shared

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

// Layout wraps every page, including the 404 and error views.
func Layout(c *ui.Ctx, page ui.Node) ui.Node {
	router := app.UseRouter(c)
	session := app.UseAppData(c, SessionData)
	flags := app.UseAppData(c, FlagsData)
	theme, setTheme := c.UseState("dark")
	logout := rpc.UseMutation(c, LogoutRPC)

	nav := func(testID, href, label string) ui.Node {
		return app.Link(href, ui.Data("testid", testID), ui.IfItem(router.Path == href, ui.Class("active")), ui.Text(label))
	}

	auth := "guest"
	if session.User != "" {
		auth = "user=" + session.User
	}

	return ui.Div(ui.Class("shell"), ui.Data("theme", theme), ui.Data("testid", "shell"),
		ui.Header(
			ui.Nav(
				nav("nav-home", "/", "Home"),
				nav("nav-forms", "/forms", "Forms"),
				nav("nav-boundary", "/boundary", "Boundary"),
				nav("nav-item", "/items/a%20b", "Item"),
				nav("nav-boom", "/boom", "Boom"),
				nav("nav-panic", "/boom?mode=panic", "Panic"),
				nav("nav-missing", "/missing-page", "Missing"),
				nav("nav-account", "/account", "Account"),
				nav("nav-lab", "/lab", "Lab"),
				nav("nav-interop", "/interop", "Interop"),
				nav("nav-about", "/about", "About"),
				nav("nav-live", "/live", "Live"),
			),
			ui.Span(ui.Data("testid", "auth-status"), ui.Text(auth)),
			ui.If(session.User != "", ui.Button(ui.Data("testid", "logout"), ui.OnClick(func() {
				logout.Run(LogoutReq{}, func(LogoutResp) { router.Navigate("/") })
			}), ui.Text("Sign out"))),
			ui.Button(ui.Data("testid", "toggle-theme"), ui.OnClick(func() {
				if theme == "dark" {
					setTheme("light")
				} else {
					setTheme("dark")
				}
			}), ui.Text("Theme")),
			ui.If(router.Loading, ui.Span(ui.Data("testid", "loading"), ui.Text("Loading..."))),
		),
		ui.If(flags.Beta, ui.P(ui.Data("testid", "beta"), ui.Text("Beta features on"))),
		ui.Main(page),
	)
}

// NotFoundPage renders unmatched paths and loaders returning app.NotFound().
func NotFoundPage(c *ui.Ctx, path string) ui.Node {
	session := app.UseAppData(c, SessionData)
	return ui.Section(ui.Data("testid", "not-found"),
		ui.H1(ui.Text("Not found")),
		ui.P(ui.Textf("No page at %s (user=%s)", path, session.User)),
	)
}

// ErrorPage renders loader errors. In prod, untyped errors arrive as a generic
// "Internal server error"; app.StatusError messages come through as written.
func ErrorPage(c *ui.Ctx, status int, msg string) ui.Node {
	return ui.Section(ui.Data("testid", "error-view"),
		ui.H1(ui.Textf("Error %d", status)),
		ui.P(ui.Data("testid", "error-message"), ui.Text(msg)),
	)
}

// AboutPage has no props; the server registers it with a nil loader.
func AboutPage(c *ui.Ctx, _ struct{}) ui.Node {
	return ui.Section(ui.Data("testid", "about"), ui.H1(ui.Text("About")), ui.P(ui.Text("The pogo e2e fixture app.")))
}
