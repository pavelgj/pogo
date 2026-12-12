package e2e

import (
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// The examples are what users copy first, so they get smoke tests: build with the Go
// compiler (TestApp covers TinyGo), hydrate, click through the main features.

func TestExampleDemo(t *testing.T) {
	app := harness.Start(t, "../examples/demo", harness.Build{Compiler: harness.Go})
	p := app.Open(t, "/")
	if r := app.Get(t, "/"); r.Header.Get("X-Powered-By") != "pogo" {
		t.Errorf("demo middleware header missing")
	}

	p.Click(tid("inc"))
	p.WaitText("h2", "Count: 4")

	// Client-side navigation, then a typed RPC.
	p.Click(`a[href="/todos"]`)
	p.WaitPath("/todos")
	p.WaitEval(`document.querySelectorAll('.todo-item').length === 3`)
	p.Type(tid("todo-input"), "Write e2e tests")
	p.Click(tid("todo-add"))
	p.WaitEval(`document.querySelectorAll('.todo-item').length === 4`)
	p.WaitTextContains(".todo-list", "Write e2e tests")
	p.Click(tid("filter-done"))
	p.WaitPath("/todos?filter=done")
	p.WaitEval(`document.querySelectorAll('.todo-item').length === 1`)

	// Detail route with a param, and its NotFound path.
	p.Goto("/todos/1")
	p.WaitTextContains("h1", "Build VDOM and hooks in Go")
	if r := app.Get(t, "/todos/999"); r.StatusCode != 404 {
		t.Errorf("GET /todos/999 = %d, want 404", r.StatusCode)
	}

	p.Goto("/interop")
	p.WaitEval(`document.querySelectorAll('.sparkline-dot').length === 6`)
	p.Click(`.sparkline-dot[data-index="1"]`)
	p.WaitText(tid("picked"), "Picked point 2 with value 9.")
	p.Click(tid("format"))
	p.WaitText(tid("module-result"), "€1,234.50")

	p.Goto("/about")
	p.WaitTextContains("main", "go1.")
}

func TestExampleChartJSOffline(t *testing.T) {
	// TestChartJS needs the CDN; this only checks that the page renders and hydrates.
	app := harness.Start(t, "../examples/chartjs", harness.Build{Compiler: harness.Go})
	p := app.Open(t, "/")
	p.AllowErrors("chart.umd") // a failed CDN load may be reported
	p.WaitExists(tid("status"))
}

func TestExampleTailwind(t *testing.T) {
	// The Tailwind Play CDN only styles the page; the app works without it.
	app := harness.Start(t, "../examples/tailwind", harness.Build{Compiler: harness.Go})
	p := app.Open(t, "/")
	p.Click(tid("inc"))
	p.Click(tid("dec"))
	p.Click(tid("dec"))
	p.WaitText(tid("count"), "-1")
	p.MustEval(`document.querySelector('[data-testid=count]').classList.contains("text-red-500")`)
	p.Click(`[data-testid^="plan-"]`)
	p.WaitTextContains(tid("status"), "Selected: ")
}
