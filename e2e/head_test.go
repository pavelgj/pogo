package e2e

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// testHead covers UseRootAttr, UseTitle, UseTitleTemplate and UseSetAppData: the
// Layout puts the cookie-backed theme on <html> and templates every title.
func testHead(t *testing.T, app *harness.App) {
	// SSR: the theme cookie reaches <html> through app data and the custom
	// document's d.HTMLAttrs, and the template formats <title>.
	req, _ := http.NewRequest(http.MethodGet, "/about", nil)
	req.AddCookie(&http.Cookie{Name: "testapp_theme", Value: "light"})
	ssr := app.Do(t, req)
	if !regexp.MustCompile(`<html[^>]* data-theme="light"`).MatchString(ssr.Body) {
		t.Errorf("SSR <html> has no data-theme=light:\n%s", ssr.Body)
	}
	if !regexp.MustCompile(`<title>About - testapp</title>`).MatchString(ssr.Body) {
		t.Errorf("SSR title not templated:\n%s", ssr.Body)
	}

	p := app.Open(t, "/")
	theme := func(want string) {
		t.Helper()
		p.WaitEval(`document.documentElement.dataset.theme === "` + want + `"`)
	}
	theme("dark")

	// Save then set: the RPC writes the cookie, UseSetAppData re-renders without
	// a reload, and later navigations load the same value from the server.
	p.Click(tid("toggle-theme"))
	theme("light")
	p.MustEval(`document.cookie.includes("testapp_theme=light")`)
	p.Click(tid("nav-about"))
	p.WaitEval(`document.title === "About - testapp"`)
	theme("light")
	p.Reload()
	theme("light")

	// A nested UseRootAttr outranks Layout's while mounted.
	p.Click(tid("nav-lab"))
	p.WaitPath("/lab")
	p.Select(tid("preview-theme"), "sepia")
	theme("sepia")
	// Changing the saved theme underneath keeps the preview on top.
	p.Click(tid("toggle-theme"))
	p.WaitEval(`document.cookie.includes("testapp_theme=dark")`)
	theme("sepia")
	// "" means no opinion, so Layout's value shows through.
	p.Select(tid("preview-theme"), "")
	theme("dark")
	// Unmounting the page restores Layout's value.
	p.Select(tid("preview-theme"), "contrast")
	theme("contrast")
	p.Click(tid("nav-about"))
	p.WaitPath("/about")
	theme("dark")

	// UseTitle overrides the route title (and updates with each poll), the
	// template still applies, and leaving the page restores the route title.
	p.Click(tid("nav-live"))
	p.WaitEval(`/^Live #\d+ - testapp$/.test(document.title)`)
	p.Click(tid("nav-about"))
	p.WaitEval(`document.title === "About - testapp"`)

	// Error pages go through the template too.
	p.AllowErrors("navigation failed: Page not found")
	p.Click(tid("nav-missing"))
	p.WaitEval(`document.title === "404 - Not Found - testapp"`)
}
