package e2e

import (
	"fmt"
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

	// Loaded straight into /lab, SSR renders the page's body attrs over the
	// Document's own; leaving the page must restore the Document's, not keep the
	// values the page was loaded with.
	p.Goto("/lab?preview=contrast")
	body := func(class, page string) {
		t.Helper()
		p.WaitEval(fmt.Sprintf(`document.body.className === %q && (document.body.dataset.page ?? "") === %q`, class, page))
	}
	body("testapp-body lab-body", "lab")
	p.WaitEval(previewIs("contrast"))
	p.MustEval(`!document.querySelector("[data-pogo-base]")`) // consumed on hydration
	p.Click(tid("nav-about"))
	body("testapp-body", "")
	p.MustEval(`!document.body.hasAttribute("data-page")`)
	p.Click(tid("nav-lab"))
	body("testapp-body lab-body", "lab")
	p.Click(tid("nav-about"))
	body("testapp-body", "")

	// Back into /lab?preview=contrast mounts the page on the client (no SSR to
	// hydrate), and the select must still show the seeded value.
	p.Back()
	p.WaitPath("/lab")
	p.Back()
	p.WaitPath("/about")
	p.Back()
	p.WaitPath("/lab?preview=contrast")
	p.WaitEval(previewIs("contrast"))
	theme("contrast")
}

func previewIs(v string) string {
	return fmt.Sprintf(`document.querySelector('[data-testid="preview-theme"]').value === %q`, v)
}
