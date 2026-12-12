package shared

import (
	"fmt"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

// LoginPage signs in through an RPC that sets an HttpOnly cookie, then follows ?next=.
// SafeRedirectPath keeps that hop on this origin no matter what the query says.
func LoginPage(c *ui.Ctx, props LoginProps) ui.Node {
	router := app.UseRouter(c)
	user, setUser := c.UseState("alice")
	login := rpc.UseMutation(c, LoginRPC)

	submit := func() {
		login.Run(LoginReq{User: user}, func(Session) {
			router.Navigate(app.SafeRedirectPath(props.Next, "/account"))
		})
	}

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Sign in")),
		ui.Form(ui.OnSubmit(submit),
			ui.Input(ui.Data("testid", "login-user"), ui.Type("text"), ui.Value(user), ui.OnInput(setUser)),
			ui.Button(ui.Data("testid", "login-submit"), ui.Type("submit"), ui.Disabled(login.Pending), ui.Text("Sign in")),
		),
		ui.If(login.Err != nil, ui.P(ui.Data("testid", "login-error"), ui.Text(fmt.Sprint(login.Err)))),
	)
}

// AccountPage is guarded by its loader (redirects guests to /login). It also shows
// the client token as seen by the loader and by app data, both of which come from the
// X-Client-Token header that rpc.SetHeaderProvider adds to client navigations.
func AccountPage(c *ui.Ctx, props AccountProps) ui.Node {
	router := app.UseRouter(c)
	session := app.UseAppData(c, SessionData)
	flags := app.UseAppData(c, FlagsData)

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Account")),
		ui.P(ui.Data("testid", "account-summary"), ui.Textf("user=%s secret=%s loaderToken=%s appToken=%s beta=%t",
			session.User, props.Secret, props.ClientToken, session.ClientToken, flags.Beta)),
		ui.Button(ui.Data("testid", "rotate-token"), ui.OnClick(func() {
			SetClientToken("rotated-token")
			router.Reload()
		}), ui.Text("Rotate token")),
	)
}
