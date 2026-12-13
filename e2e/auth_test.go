package e2e

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// TestAuth covers a cookie session through middleware, loader redirects, app data and
// RPC/client headers.
func TestAuth(t *testing.T) {
	harness.ForEachCompiler(t, func(t *testing.T, c harness.Compiler) {
		app := harness.Start(t, "testapp", harness.Build{Compiler: c, Embed: true})
		p := app.Open(t, "/")
		p.AllowErrors("pogo: navigation failed: Page not found") // the 404 hop below
		p.WaitText(tid("auth-status"), "guest")
		p.WaitExists(tid("beta"))

		// The guarded route's loader redirects guests, also on client navigation.
		// A push keeps the origin page in history and omits the redirecting URL.
		p.Click(tid("nav-about"))
		p.WaitPath("/about")
		p.WaitExists(tid("about"))
		p.Click(tid("nav-account"))
		p.WaitPath("/login?next=/account")
		p.Back()
		p.WaitPath("/about")
		p.WaitExists(tid("about"))
		p.Click(tid("nav-account"))
		p.WaitPath("/login?next=/account")

		p.Click(tid("login-submit"))
		p.WaitPath("/account")
		// The token arrives via rpc.SetHeaderProvider on the client-side data fetch and
		// is seen by both the route loader and the app data loader.
		p.WaitText(tid("account-summary"), "user=alice secret=LAUNCH-42 loaderToken=initial-token appToken=initial-token beta=true")
		p.WaitText(tid("auth-status"), "user=alice")

		p.Click(tid("rotate-token"))
		p.WaitText(tid("account-summary"), "user=alice secret=LAUNCH-42 loaderToken=rotated-token appToken=rotated-token beta=true")

		// App data reaches the not-found view too.
		p.Click(tid("nav-missing"))
		p.WaitTextContains(tid("not-found"), "(user=alice)")

		// The session cookie is invisible to page scripts.
		if got := p.Eval[string](`document.cookie`); strings.Contains(got, "testapp_session") {
			t.Errorf("session cookie readable from JS: %q", got)
		}

		// A cold load sees the session as well.
		p.Goto("/account")
		p.WaitTextContains(tid("account-summary"), "user=alice secret=LAUNCH-42")

		p.Click(tid("logout"))
		p.WaitPath("/")
		p.WaitText(tid("auth-status"), "guest")
		// Back onto a route that now redirects replaces that entry instead of
		// leaving /account in the address bar or wiping the forward stack.
		p.Back()
		p.WaitPath("/login?next=/account")
		p.WaitExists(tid("login-submit"))
		p.MustEval(`(history.forward(), true)`)
		p.WaitPath("/")
		p.WaitExists(tid("greeting"))
		p.Goto("/account")
		p.WaitPath("/login?next=/account")
	})
}

// TestAuthHTTP checks the same guard without a browser.
func TestAuthHTTP(t *testing.T) {
	app := harness.Start(t, "testapp", harness.Build{Compiler: harness.Go, Embed: true})

	r := app.Get(t, "/account")
	if r.StatusCode/100 != 3 || r.Header.Get("Location") != "/login?next=/account" {
		t.Errorf("guest GET /account: %d Location %q", r.StatusCode, r.Header.Get("Location"))
	}
	if r.Header.Get("X-Middleware") != "on" {
		t.Errorf("middleware didn't run for a page request")
	}

	req, _ := http.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"user":"bob"}`))
	req.Header.Set("Content-Type", "application/json")
	login := app.Do(t, req)
	var session *http.Cookie
	for _, c := range login.Cookies() {
		if c.Name == "testapp_session" {
			session = c
		}
	}
	if login.StatusCode != http.StatusOK || session == nil || !session.HttpOnly {
		t.Fatalf("login: %d, cookie %+v", login.StatusCode, session)
	}

	req, _ = http.NewRequest(http.MethodGet, "/account", nil)
	req.AddCookie(session)
	if r := app.Do(t, req); r.StatusCode != http.StatusOK || !strings.Contains(r.Body, "LAUNCH-42") {
		t.Errorf("signed-in GET /account: %d", r.StatusCode)
	}
}
