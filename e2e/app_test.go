package e2e

import (
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pavelgj/pogo/e2e/harness"
)

// TestApp runs the testapp's production build (embedded assets) for each compiler.
// Subtests share one server process and each opens its own page.
func TestApp(t *testing.T) {
	harness.ForEachCompiler(t, func(t *testing.T, c harness.Compiler) {
		app := harness.Start(t, "testapp", harness.Build{Compiler: c, Embed: true})

		t.Run("assets", func(t *testing.T) { testAssets(t, app) })
		t.Run("document", func(t *testing.T) { testDocument(t, app) })
		t.Run("home", func(t *testing.T) { testHome(t, app) })
		t.Run("local time", func(t *testing.T) { testLocalTime(t, app) })
		t.Run("forms", func(t *testing.T) { testForms(t, app) })
		t.Run("error boundary", func(t *testing.T) { testErrorBoundary(t, app) })
		t.Run("navigation", func(t *testing.T) { testNavigation(t, app) })
		t.Run("error view hydrates", func(t *testing.T) { testErrorViewHydrates(t, app) })
		t.Run("wire", func(t *testing.T) { testWire(t, app) })
		t.Run("live", func(t *testing.T) { testLive(t, app) })
		t.Run("head", func(t *testing.T) { testHead(t, app) })
		t.Run("stream", func(t *testing.T) { testStream(t, app) })
	})
}

var wasmURL = regexp.MustCompile(`/_pogo/app\.[0-9a-f]+\.wasm`)

func testAssets(t *testing.T, app *harness.App) {
	home := app.Get(t, "/")
	if home.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", home.StatusCode)
	}
	wasm := wasmURL.FindString(home.Body)
	if wasm == "" {
		t.Fatalf("no hashed wasm URL in SSR HTML:\n%s", home.Body)
	}

	// The embedded build serves precompressed variants and falls back to identity.
	// `pogo build` only writes .br files when the brotli CLI is installed (CI has it).
	encodings := []string{"br", "gzip", "identity"}
	if _, err := exec.LookPath("brotli"); err != nil {
		t.Log("brotli not installed; skipping the br variant")
		encodings = encodings[1:]
	}
	for _, enc := range encodings {
		req, _ := http.NewRequest(http.MethodGet, wasm, nil)
		req.Header.Set("Accept-Encoding", enc)
		resp := app.Do(t, req)
		want := enc
		if enc == "identity" {
			want = ""
			if !strings.HasPrefix(resp.Body, "\x00asm") {
				t.Errorf("identity wasm body doesn't start with the wasm magic")
			}
		}
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Encoding") != want {
			t.Errorf("%s: status %d, Content-Encoding %q; want 200, %q", enc, resp.StatusCode, resp.Header.Get("Content-Encoding"), want)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
			t.Errorf("%s: Cache-Control %q, want immutable", enc, cc)
		}
	}

	// Original public paths stay reachable, revalidated on every use.
	logo := app.Get(t, "/public/logo.svg")
	if logo.StatusCode != http.StatusOK || logo.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("/public/logo.svg: %d, Cache-Control %q", logo.StatusCode, logo.Header.Get("Cache-Control"))
	}
	if r := app.Get(t, "/public/icons/badge.svg"); r.StatusCode != http.StatusOK {
		t.Errorf("nested public file: %d", r.StatusCode)
	}

	// generated.css only exists because beforeBuild wrote it.
	gen := regexp.MustCompile(`/public/generated\.[0-9a-f]+\.css`).FindString(home.Body)
	if gen == "" {
		t.Fatalf("no hashed generated.css link in SSR HTML (beforeBuild didn't run?)")
	}
	if r := app.Get(t, gen); !strings.Contains(r.Body, "generated-marker") {
		t.Errorf("%s: %d %q", gen, r.StatusCode, r.Body)
	}
}

func testDocument(t *testing.T, app *harness.App) {
	p := app.Open(t, "/")
	p.MustEval(`document.compatMode === "CSS1Compat"`) // <!doctype html> present
	p.MustEval(`window.__docBoot === "ready"`)
	p.MustEval(`document.documentElement.lang === "en"`)
	p.MustEval(`document.body.classList.contains("testapp-body")`)
	p.MustEval(`/\/public\/logo\.[0-9a-f]+\.svg$/.test(document.querySelector('link[rel=icon]').href)`)
	p.MustEval(`document.querySelector('meta[property="og:title"], meta[name="og:title"]')?.content === "testapp home"`)
	if got := p.Eval[string](`document.title`); got != "Home - testapp" {
		t.Errorf("title = %q", got)
	}

	// Loader data that tries to close the props <script> must stay inert text.
	p.MustEval(`window.__xss === undefined`)
	p.WaitText(tid("breaker"), `</script><script>window.__xss = true</script>`)
}

func testHome(t *testing.T, app *harness.App) {
	p := app.Open(t, "/")
	p.WaitText(tid("greeting"), "Hello, pogo")
	p.WaitText(tid("effect-runs"), "Mount effects: 1")

	p.Click(tid("inc"))
	p.Click(tid("inc"))
	p.WaitText(tid("count"), "Count: 2 (doubled: 4)")

	p.Type(tid("note"), "hi there")
	p.WaitText(tid("note-echo"), `Note: "hi there"`)
	p.WaitText(tid("effect-runs"), "Mount effects: 1") // re-renders didn't remount

	// Reordering a keyed list moves DOM nodes rather than rewriting them.
	p.MustEval(`(window.__first = document.querySelector('[data-testid="item-a"]'))`)
	p.Click(tid("reverse"))
	p.WaitEval(`[...document.querySelectorAll('[data-testid=items] li')].map(li => li.dataset.testid).join() === "item-c,item-b,item-a"`)
	p.MustEval(`document.querySelector('[data-testid="item-a"]') === window.__first`)
	p.Click(tid("add-item"))
	p.WaitText(tid("item-n4"), "Item n4")
}

// testLocalTime covers UseHydrated: SSR renders a placeholder because the server's
// zone means nothing to the reader, then the client fills in the browser-local time,
// checked in a zone with an unusual offset.
func testLocalTime(t *testing.T, app *harness.App) {
	const sel = `[data-testid="local-time"]`
	ssr := app.Get(t, "/").Body
	if !regexp.MustCompile(`<time data-testid="local-time" datetime="[^"]+">--:--</time>`).MatchString(ssr) {
		t.Errorf("SSR should render the placeholder:\n%s", ssr)
	}

	p := harness.NewPage(t, app.URL)
	p.SetTimezone("Pacific/Chatham") // UTC+12:45, +13:45 in summer
	p.Goto("/")
	p.MustEval(`Intl.DateTimeFormat().resolvedOptions().timeZone === "Pacific/Chatham"`)
	want := p.Eval[string](`(() => {
		const d = new Date(document.querySelector('` + sel + `').dateTime);
		return String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
	})()`)
	p.WaitText(sel, want)
}

func testForms(t *testing.T, app *harness.App) {
	p := app.Open(t, "/forms")
	p.Type(tid("name"), "Ada")
	p.Type(tid("bio"), "line one")
	p.Select(tid("color"), "blue")
	p.Click(tid("agree"))
	p.Click(tid("submit"))
	p.WaitText(tid("form-result"), "name=Ada bio=line one color=blue agree=true")
	// Submitting must not have triggered a full page load.
	if got := p.Path(); got != "/forms" {
		t.Errorf("path after submit = %q", got)
	}
}

func testErrorBoundary(t *testing.T, app *harness.App) {
	p := app.Open(t, "/boundary")
	p.AllowErrors("crashy widget exploded") // the boundary may log what it caught
	p.WaitText(tid("crashy-ok"), "Widget healthy")
	p.Click(tid("toggle-crash"))
	p.WaitTextContains(tid("eb-fallback"), "crashy widget exploded")
	p.Click(tid("toggle-crash"))
	p.WaitText(tid("crashy-ok"), "Widget healthy")
}

func testNavigation(t *testing.T, app *harness.App) {
	p := app.Open(t, "/")
	p.AllowErrors("pogo: navigation failed") // logged for the error and 404 hops below
	p.MustEval(`(window.__spa = true)`)      // survives only client-side navigations

	p.Click(tid("nav-about"))
	p.WaitExists(tid("about"))
	p.WaitPath("/about")
	if got := p.Eval[string](`document.title`); got != "About - testapp" {
		t.Errorf("title = %q", got)
	}
	// Route-managed meta from the previous page is removed.
	p.MustEval(`document.querySelector('meta[property="og:title"], meta[name="og:title"]') === null`)

	p.Click(tid("nav-item"))
	p.WaitText(tid("item-id"), "a b")
	p.WaitEval(`document.title === "Item a b - testapp"`)

	// Untyped loader errors are masked in prod.
	p.Click(tid("nav-boom"))
	p.WaitText(tid("error-message"), "Internal server error")
	if strings.Contains(p.Eval[string](`document.body.innerHTML`), "hunter2") {
		t.Error("loader error detail leaked to the page")
	}
	// Clicking the failed link again retries the load (replacing the history
	// entry, checked by the Backs below) instead of being a same-URL no-op.
	const dataFetches = `performance.getEntriesByType("resource").filter(e => e.name.includes("/_pogo/data?path=%2Fboom")).length`
	before := p.Eval[int](dataFetches)
	p.Click(tid("nav-boom"))
	p.WaitEval(fmt.Sprintf(`%s > %d`, dataFetches, before))
	p.WaitText(tid("error-message"), "Internal server error")

	p.Click(tid("nav-missing"))
	p.WaitTextContains(tid("not-found"), "No page at /missing-page")

	// A panicking loader is answered with JSON PageData, so the error view renders in
	// place (window.__spa survives) instead of a full reload into a raw 500.
	p.Click(tid("nav-panic"))
	p.WaitPath("/boom?mode=panic")
	p.WaitText(tid("error-message"), "Internal server error")
	p.MustEval(`window.__spa === true`)
	p.Back()
	p.WaitPath("/missing-page")

	p.Back()
	p.WaitPath("/boom")
	p.WaitText(tid("error-message"), "Internal server error")
	p.Back()
	p.WaitPath("/items/a%20b")

	p.MustEval(`window.__spa === true`)

	// A newer navigation supersedes a slow one: the slow fetch is aborted (its
	// loader sees a cancelled context) and its response never replaces /about.
	p.Click(tid("nav-lab"))
	p.WaitPath("/lab")
	p.Click(tid("nav-slow"))
	p.WaitExists(tid("loading"))
	p.Click(tid("nav-about"))
	p.WaitPath("/about")
	p.WaitExists(tid("about"))
	time.Sleep(2 * time.Second) // outlast the slow loader
	p.WaitPath("/about")
	p.MustEval(`document.title === "About - testapp"`)
	p.Click(tid("nav-lab"))
	p.WaitEval(`/cancelled loads: [1-9]/.test(document.querySelector('[data-testid="lab-cancelled"]')?.textContent)`)
	p.MustEval(`window.__spa === true`)
}

func testErrorViewHydrates(t *testing.T, app *harness.App) {
	// A cold load of an error page still hydrates the layout around it.
	p := app.Open(t, "/boom")
	p.WaitText(tid("error-message"), "Internal server error")
	p.Click(tid("toggle-theme"))
	p.WaitEval(`document.documentElement.dataset.theme === "light"`)

	// A nil loader route works on a cold load too.
	p.Goto("/about")
	p.WaitExists(tid("about"))
}

func testWire(t *testing.T, app *harness.App) {
	p := app.Open(t, "/lab")
	p.WaitText(tid("lab-initial"),
		`text=héllo <b> bytes=[0 1 2 255] raw={"k":[1,2]} nilIsNil=true emptyLen=0 labels=map[a:1 b:2] large=9007199254740993 note=nil secret=""`)
	p.Click(tid("run-echo"))
	p.WaitText(tid("echo-result"),
		`text=héllo <b> bytes=[0 1 2 254 255] raw={"nested":true} nilIsNil=true emptyLen=0 labels=map[x:1] large=9007199254740993 note=hi secret=""`)

	// RPC endpoints only accept their declared method.
	r := app.Get(t, "/api/echo")
	if r.StatusCode != http.StatusMethodNotAllowed || r.Header.Get("Allow") != http.MethodPost {
		t.Errorf("GET /api/echo: %d, Allow %q", r.StatusCode, r.Header.Get("Allow"))
	}
}
