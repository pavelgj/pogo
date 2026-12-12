package e2e

import (
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pavelgj/pogo/e2e/harness"
)

// TestInterop drives the testapp's jsi wrappers around vendored JS (no network).
func TestInterop(t *testing.T) {
	harness.ForEachCompiler(t, func(t *testing.T, c harness.Compiler) {
		app := harness.Start(t, "testapp", harness.Build{Compiler: c, Embed: true})
		p := app.Open(t, "/")
		p.Click(tid("nav-interop"))

		// UseScript loaded the UMD library once and the wrapper created one instance.
		p.WaitEval(`document.querySelectorAll('.sparkline-dot').length === 6`)
		p.MustEval(`Sparkline.active === 1`)
		p.MustEval(`document.querySelectorAll('script[src*="sparkline"]').length === 1`)

		// JS calls back into Go through a UseFunc callback.
		p.Click(`.sparkline-dot[data-index="2"]`)
		p.WaitText(tid("picked"), "idx=2 val=6")

		// Go state changes are pushed into the live instance.
		p.Click(tid("add-point"))
		p.WaitEval(`document.querySelectorAll('.sparkline-dot').length === 7`)
		p.MustEval(`Sparkline.active === 1`)
		p.Click(`.sparkline-dot[data-index="6"]`)
		p.WaitText(tid("picked"), "idx=6 val=10")

		// ES module import plus a promise awaited off the event goroutine.
		p.Click(tid("format"))
		p.WaitText(tid("module-result"), "€1,234.50")

		// A JS exception is returned as an error, not a crash.
		p.Click(tid("misuse"))
		p.WaitTextContains(tid("module-result"), "TypeError")

		// A caller pinning SRI on a script already loaded without it gets an error,
		// not loaded=true.
		p.Click(tid("pin-check"))
		p.WaitTextContains(tid("pinned-result"), "already added without integrity")
		p.MustEval(`document.querySelectorAll('script[src*="sparkline"]').length === 1`)

		// Unmounting the page destroys the instance; coming back recreates it without
		// loading the script again.
		p.Click(tid("nav-about"))
		p.WaitExists(tid("about"))
		p.MustEval(`Sparkline.active === 0`)
		p.Click(tid("nav-interop"))
		p.WaitEval(`Sparkline.active === 1 && document.querySelectorAll('.sparkline-dot').length === 6`)
		p.MustEval(`document.querySelectorAll('script[src*="sparkline"]').length === 1`)
	})
}

// TestChartJS runs examples/chartjs, which loads Chart.js from jsDelivr. It skips when
// the CDN is unreachable.
func TestChartJS(t *testing.T) {
	requireCDN(t)
	app := harness.Start(t, "../examples/chartjs", harness.Build{Compiler: harness.Go})

	html := app.Get(t, "/").Body
	if !containsAll(html, `<canvas aria-label="Votes per color" role="img"></canvas>`, "Loading chart...") {
		t.Fatalf("SSR should render an empty canvas and a loading placeholder:\n%s", html)
	}

	const chart = `Chart.getChart(document.querySelector('canvas'))`
	p := app.Open(t, "/")
	p.WaitEval(`window.Chart && ` + chart + ` && !document.querySelector('.chart-status')`)
	p.MustEval(`(window.__first = ` + chart + `)`)
	p.MustEval(chart + `.config.type === "bar"`)
	p.MustEval(`JSON.stringify(` + chart + `.data.datasets[0].data) === "[12,19,3,5,2,3]"`)
	p.MustEval(chart + `.options.scales.y.beginAtZero === true`)
	p.MustEval(`Object.keys(Chart.instances).length === 1`)
	p.MustEval(`(() => { const s = document.querySelector('script[src*="chart.umd"]'); return s.integrity.startsWith("sha384-") && s.crossOrigin === "anonymous"; })()`)

	// Click the middle of bar 1 once the default 1s animation has settled, so hit
	// testing sees final positions. The mousemove first is what a real user does.
	time.Sleep(1300 * time.Millisecond)
	p.MustEval(`(() => {
		const c = ` + chart + `;
		const bar = c.getDatasetMeta(0).data[1];
		const r = c.canvas.getBoundingClientRect();
		const x = r.left + bar.x, y = r.top + (bar.y + bar.base) / 2;
		c.canvas.dispatchEvent(new MouseEvent("mousemove", { clientX: x, clientY: y, bubbles: true }));
		c.canvas.dispatchEvent(new MouseEvent("click", { clientX: x, clientY: y, bubbles: true }));
		return true;
	})()`)
	p.WaitText(tid("status"), "Voted for Blue (20 votes).")
	p.WaitText(tid("total"), "Total: 45 votes")
	// Data changes go through update() on the same instance.
	p.WaitEval(`JSON.stringify(` + chart + `.data.datasets[0].data) === "[12,20,3,5,2,3]"`)
	p.MustEval(chart + ` === window.__first`)

	// A type change recreates the chart with the current data.
	p.Click(tid("type-line"))
	p.WaitEval(chart + `?.config.type === "line"`)
	p.MustEval(chart + ` !== window.__first && Object.keys(Chart.instances).length === 1`)
	p.MustEval(`JSON.stringify(` + chart + `.data.datasets[0].data) === "[12,20,3,5,2,3]"`)

	p.MustEval(`(window.__first = ` + chart + `)`)
	p.Click(tid("reset"))
	p.WaitText(tid("status"), "Votes reset.")
	p.WaitEval(`JSON.stringify(` + chart + `.data.datasets[0].data) === "[12,19,3,5,2,3]"`)
	p.MustEval(chart + ` === window.__first`)
}

var cdn struct {
	once sync.Once
	err  error
}

// requireCDN skips the test when cdn.jsdelivr.net can't be reached, unless
// E2E_REQUIRE_NETWORK is set.
func requireCDN(t *testing.T) {
	t.Helper()
	harness.SkipIfShort(t)
	cdn.once.Do(func() {
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Head("https://cdn.jsdelivr.net/npm/chart.js@4.6.3/dist/chart.umd.min.js")
		if err == nil {
			resp.Body.Close()
		}
		cdn.err = err
	})
	if cdn.err != nil {
		if os.Getenv("E2E_REQUIRE_NETWORK") != "" {
			t.Fatalf("CDN unreachable: %v", cdn.err)
		}
		t.Skipf("CDN unreachable: %v", cdn.err)
	}
}
