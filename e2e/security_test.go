package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// TestSecurityHTTP pins the server-side hardening of a prod (embed) build. Most cases
// started life as QA findings; keep them here as regressions.
func TestSecurityHTTP(t *testing.T) {
	app := harness.Start(t, "testapp", harness.Build{Compiler: harness.Go, Embed: true})

	rpcReq := func(body string, headers map[string]string) *http.Request {
		req, _ := http.NewRequest(http.MethodPost, "/api/echo", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		return req
	}

	t.Run("guarded data fetch redirects", func(t *testing.T) {
		r := app.Get(t, "/_pogo/data?path=/account")
		var pd struct {
			Redirect string `json:"redirect"`
		}
		if err := json.Unmarshal([]byte(r.Body), &pd); err != nil {
			t.Fatalf("data response %d: %v: %.200s", r.StatusCode, err, r.Body)
		}
		if pd.Redirect != "/login?next=/account" || strings.Contains(r.Body, "LAUNCH-42") {
			t.Errorf("guest data fetch: %.300s", r.Body)
		}
	})

	t.Run("encoded paths hit the same guard", func(t *testing.T) {
		for _, path := range []string{"/%61ccount", "/account/", "//account"} {
			r := app.Get(t, path)
			if strings.Contains(r.Body, "LAUNCH-42") || r.StatusCode == http.StatusOK {
				t.Errorf("GET %s: %d, leaked=%t", path, r.StatusCode, strings.Contains(r.Body, "LAUNCH-42"))
			}
		}
	})

	t.Run("trailing slash is canonicalized", func(t *testing.T) {
		r := app.Get(t, "/about/")
		if r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "/about" {
			t.Errorf("GET /about/: %d Location %q", r.StatusCode, r.Header.Get("Location"))
		}
	})

	t.Run("rpc rejects non-json bodies", func(t *testing.T) {
		r := app.Do(t, rpcReq(`{}`, map[string]string{"Content-Type": "text/plain"}))
		if r.StatusCode != http.StatusUnsupportedMediaType {
			t.Errorf("text/plain: %d, want 415", r.StatusCode)
		}
	})

	t.Run("rpc rejects cross-site requests", func(t *testing.T) {
		r := app.Do(t, rpcReq(`{}`, map[string]string{
			"Sec-Fetch-Site": "cross-site",
			"Origin":         "https://evil.example",
		}))
		if r.StatusCode != http.StatusForbidden {
			t.Errorf("cross-site: %d, want 403", r.StatusCode)
		}
	})

	t.Run("rpc rejects trailing data", func(t *testing.T) {
		r := app.Do(t, rpcReq(`{"text":"a"} {"text":"b"}`, nil))
		if r.StatusCode != http.StatusBadRequest {
			t.Errorf("trailing JSON: %d, want 400", r.StatusCode)
		}
	})

	t.Run("rpc caps body size", func(t *testing.T) {
		big := `{"text":"` + strings.Repeat("x", 2<<20) + `"}`
		r := app.Do(t, rpcReq(big, nil))
		if r.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("2MiB body: %d, want 413", r.StatusCode)
		}
	})

	t.Run("loader errors are masked", func(t *testing.T) {
		for _, path := range []string{"/boom", "/_pogo/data?path=/boom", "/boom?mode=panic", "/_pogo/data?path=" + url.QueryEscape("/boom?mode=panic")} {
			r := app.Get(t, path)
			if r.StatusCode != http.StatusInternalServerError || strings.Contains(r.Body, "hunter2") {
				t.Errorf("GET %s: %d, leaked=%t", path, r.StatusCode, strings.Contains(r.Body, "hunter2"))
			}
		}
	})

	t.Run("response headers", func(t *testing.T) {
		page := app.Get(t, "/")
		if got := page.Header.Get("Cache-Control"); got != "private, no-cache" {
			t.Errorf("page Cache-Control %q", got)
		}
		echo := app.Do(t, rpcReq(`{"text":"hi"}`, nil))
		if got := echo.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("rpc Cache-Control %q", got)
		}
		for name, r := range map[string]harness.Response{"page": page, "rpc": echo, "asset": app.Get(t, "/public/styles.css")} {
			if got := r.Header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("%s X-Content-Type-Options %q", name, got)
			}
		}
	})

	t.Run("public directories are not listed", func(t *testing.T) {
		for _, path := range []string{"/public/", "/public/icons/", "/public/vendor"} {
			if r := app.Get(t, path); r.StatusCode != http.StatusNotFound || strings.Contains(r.Body, "badge.svg") || strings.Contains(r.Body, "sparkline.js") {
				t.Errorf("GET %s: %d %.200s", path, r.StatusCode, r.Body)
			}
		}
	})

	t.Run("public serves no traversal", func(t *testing.T) {
		for _, path := range []string{"/public/../pogo.json", "/public/%2e%2e/pogo.json", "/public/..%2fpogo.json"} {
			// An absolute URL with Opaque set sends the path verbatim; a relative one
			// would get its dot segments resolved away before the request goes out.
			req, _ := http.NewRequest(http.MethodGet, app.URL, nil)
			req.URL.Opaque = path
			r := app.Do(t, req)
			if r.StatusCode == http.StatusOK || strings.Contains(r.Body, "beforeBuild") {
				t.Errorf("GET %s: %d, served pogo.json=%t", path, r.StatusCode, strings.Contains(r.Body, "beforeBuild"))
			}
		}
	})
}

// TestSecurityBrowser covers client-side navigation sinks: untrusted ?next= values and
// arbitrary router.Navigate targets must never run script or leave the origin.
func TestSecurityBrowser(t *testing.T) {
	harness.ForEachCompiler(t, func(t *testing.T, c harness.Compiler) {
		app := harness.Start(t, "testapp", harness.Build{Compiler: c, Embed: true})
		origin, err := url.Parse(app.URL)
		if err != nil {
			t.Fatal(err)
		}
		stayedHome := func(t *testing.T, p *harness.Page) {
			t.Helper()
			if got := p.Eval[string](`location.host`); got != origin.Host {
				t.Errorf("left the origin: %q", got)
			}
			if p.Eval[bool](`window.__nav_js_ran !== undefined`) {
				t.Errorf("javascript: URL executed")
			}
		}

		t.Run("login next", func(t *testing.T) {
			for _, next := range []string{
				"javascript://%0avoid(window.__nav_js_ran=1)",
				"javascript:window.__nav_js_ran=1",
				"//evil.example/x",
				`/\evil.example`,
				"https://evil.example/",
			} {
				p := app.Open(t, "/login?next="+url.QueryEscape(next))
				p.AllowErrors("pogo: navigation failed")
				p.Click(tid("login-submit"))
				// SafeRedirectPath falls back to /account for anything off-origin.
				p.WaitPath("/account")
				p.WaitTextContains(tid("account-summary"), "user=alice")
				stayedHome(t, p)
				p.Click(tid("logout"))
				p.WaitPath("/")
			}
		})

		t.Run("raw navigate targets", func(t *testing.T) {
			p := app.Open(t, "/lab")
			p.AllowErrors("pogo:")
			for _, target := range []string{
				"javascript:window.__nav_js_ran=1",
				" JavaScript:window.__nav_js_ran=1",
				"data:text/html,<script>parent.__nav_js_ran=1</script>",
				"//evil.example/x",
				`/\evil.example`,
			} {
				p.Fill(tid("nav-target"), target)
				p.Click(tid("nav-go"))
				stayedHome(t, p)
				// The app stays alive and on a same-origin page.
				p.WaitExists(tid("nav-go"))
			}
			p.Fill(tid("nav-target"), "/about")
			p.Click(tid("nav-go"))
			p.WaitPath("/about")
		})

	})
}
