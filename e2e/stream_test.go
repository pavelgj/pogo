package e2e

import (
	"strconv"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// testStream covers /stream: a streaming RPC read incrementally by fetch in
// WASM, its final result, errors before and after the first chunk, and Cancel
// aborting the request so the server handler stops.
func testStream(t *testing.T, app *harness.App) {
	p := app.Open(t, "/stream")
	p.WaitHydrated()

	t.Run("chunks arrive incrementally", func(t *testing.T) {
		p.Click(tid("stream-run"))
		// Some chunks are on screen while the stream is still running.
		p.WaitEval(`(() => {
			const chunks = document.querySelector('[data-testid="stream-chunks"]').textContent;
			const result = document.querySelector('[data-testid="stream-result"]').textContent;
			return chunks !== "" && chunks !== "1 2 3 4 5" && result === "";
		})()`)
		p.WaitText(tid("stream-result"), "total=15")
		p.WaitText(tid("stream-chunks"), "1 2 3 4 5")
		p.WaitText(tid("stream-pending"), "pending=false")
	})

	t.Run("stop cancels the server handler", func(t *testing.T) {
		cancelled := func() int {
			t.Helper()
			return p.Eval[int](`+document.querySelector('[data-testid="stream-cancelled"]').textContent.slice("cancelled=".length)`)
		}
		before := cancelled()
		p.Click(tid("stream-slow"))
		p.WaitTextContains(tid("stream-chunks"), "3")
		p.Click(tid("stream-stop"))
		p.WaitText(tid("stream-pending"), "pending=false")
		got := p.Text(tid("stream-chunks"))
		// The status query polls, so the server-side count shows up on its own.
		p.WaitEval(`+document.querySelector('[data-testid="stream-cancelled"]').textContent.slice("cancelled=".length) > ` + strconv.Itoa(before))
		if now := p.Text(tid("stream-chunks")); now != got {
			t.Errorf("chunks kept arriving after Stop: %q, then %q", got, now)
		}
		if p.Exists(tid("stream-error")) || p.Text(tid("stream-result")) != "" {
			t.Error("a cancelled stream reported an error or a result")
		}
	})

	t.Run("error before the first chunk", func(t *testing.T) {
		p.Click(tid("stream-invalid"))
		p.WaitTextContains(tid("stream-error"), "n must be positive")
		p.WaitText(tid("stream-pending"), "pending=false")
	})

	t.Run("in-band error keeps earlier chunks", func(t *testing.T) {
		p.Click(tid("stream-fail"))
		p.WaitTextContains(tid("stream-error"), "failed at 3")
		if got := p.Text(tid("stream-chunks")); got != "1 2" {
			t.Errorf("chunks = %q, want %q", got, "1 2")
		}
		if got := p.Text(tid("stream-result")); got != "" {
			t.Errorf("result = %q after an error", got)
		}
	})
}
