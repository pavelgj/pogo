package e2e

import (
	"strconv"
	"testing"
	"time"

	"github.com/pavelgj/pogo/e2e/harness"
)

// testLive covers /live: a polled GET UseQuery, sort in the URL via shallow Replace,
// a keyboard shortcut opening an autofocused palette, pointer offsets, and hydration
// patching a mismatched attribute.
func testLive(t *testing.T, app *harness.App) {
	p := app.Open(t, "/live")
	p.WaitHydrated()

	// SSR renders data-render="server"; hydration patches it to the client's value.
	p.WaitEval(`document.querySelector('[data-testid="live"]').dataset.render === "client"`)

	seq := func() int {
		t.Helper()
		return p.Eval[int](`+document.querySelector('[data-testid="live-seq"]').textContent.slice("seq=".length)`)
	}
	dataFetches := func() int {
		t.Helper()
		return p.Eval[int](`performance.getEntriesByType('resource').filter(e => e.name.includes('/_pogo/data')).length`)
	}

	t.Run("polling", func(t *testing.T) {
		start := seq()
		p.WaitEval(`+document.querySelector('[data-testid="live-seq"]').textContent.slice(4) >= ` + strconv.Itoa(start+3))
		// Polls are GETs with the request in ?q=.
		p.MustEval(`performance.getEntriesByType('resource').some(e => e.name.includes('/api/stats?q='))`)

		p.Click(tid("toggle-poll"))
		p.WaitText(tid("toggle-poll"), "Resume")
		time.Sleep(300 * time.Millisecond) // let a poll already in flight land
		paused := seq()
		time.Sleep(700 * time.Millisecond)
		if got := seq(); got != paused {
			t.Errorf("seq moved from %d to %d while paused", paused, got)
		}
	})

	t.Run("shallow sort", func(t *testing.T) {
		runs := p.Text(tid("live-loader-runs"))
		fetches := dataFetches()

		p.Click(tid("sort-cpu"))
		p.WaitPath("/live?sort=cpu")
		// The request changed, so UseQuery refetches even with polling paused.
		p.WaitText(tid("live-sort"), "sort=cpu")
		p.MustEval(`performance.getEntriesByType('resource').some(e => e.name.includes('/api/stats?q=') && decodeURIComponent(e.name).includes('"sort":"cpu"'))`)

		if got := p.Text(tid("live-loader-runs")); got != runs {
			t.Errorf("loader ran on a shallow Replace: %q, was %q", got, runs)
		}
		if got := dataFetches(); got != fetches {
			t.Errorf("/_pogo/data fetches: %d, was %d", got, fetches)
		}

		// A full load reads the sort on the server and seeds UseQuery with it.
		p.Goto("/live?sort=mem")
		p.WaitText(tid("live-sort"), "sort=mem")
	})

	t.Run("palette shortcut", func(t *testing.T) {
		// dispatchEvent returns false when a handler called preventDefault.
		p.MustEval(`!document.querySelector('[data-testid="live"]').dispatchEvent(
			new KeyboardEvent('keydown', {key: 'k', ctrlKey: true, bubbles: true, cancelable: true}))`)
		p.WaitExists(tid("palette"))
		p.WaitEval(`document.activeElement?.dataset.testid === "palette-input"`)

		p.MustEval(`document.activeElement.dispatchEvent(
			new KeyboardEvent('keydown', {key: 'Escape', bubbles: true}))`)
		p.WaitGone(tid("palette"))
	})

	t.Run("pointer offsets", func(t *testing.T) {
		p.MustEval(`(() => {
			const pad = document.querySelector('[data-testid="pad"]');
			const r = pad.getBoundingClientRect();
			return pad.dispatchEvent(new MouseEvent('mousemove', {clientX: r.left + 30, clientY: r.top + 20, bubbles: true}));
		})()`)
		// Allow a pixel of rounding when the pad sits at a fractional position.
		p.WaitEval(`(() => {
			const [x, y] = document.querySelector('[data-testid="pad-pos"]').textContent.split(',').map(Number);
			return Math.abs(x - 30) <= 1 && Math.abs(y - 20) <= 1;
		})()`)
	})

	p.NoPageErrors(t)
}
