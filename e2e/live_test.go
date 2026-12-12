package e2e

import (
	"strconv"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/pavelgj/pogo/e2e/harness"
)

// testLive covers /live: a polled GET UseQuery, sort in the URL via shallow Replace,
// document-level hotkeys opening a native modal palette, a stick-to-bottom log,
// element measurement, pointer offsets, and hydration patching a mismatched attribute.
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

	t.Run("palette hotkey", func(t *testing.T) {
		// "mod" follows the platform: Cmd on macOS, Ctrl elsewhere.
		mod := chromedp.ModifierCtrl
		if p.Eval[bool](`/mac|iphone|ipad/i.test(navigator.userAgentData?.platform || navigator.platform)`) {
			mod = chromedp.ModifierMeta
		}
		p.MustEval(`document.querySelector('[data-testid="refetch"]').focus(), true`)

		// The listener is on document, so a key on any element (or none) works.
		p.Press("k", mod)
		p.WaitEval(`document.querySelector('[data-testid="palette"]').matches(':modal')`)
		p.WaitEval(`document.activeElement?.dataset.testid === "palette-input"`)

		// A real Escape closes the native modal; its close event syncs the state,
		// and the browser restores focus to where it was.
		p.Press(kb.Escape)
		p.WaitEval(`document.querySelector('[data-testid="palette"]').dataset.open === "false"`)
		p.MustEval(`!document.querySelector('[data-testid="palette"]').open`)
		p.WaitEval(`document.activeElement?.dataset.testid === "refetch"`)

		// Reopening proves the state was synced back to closed.
		p.Press("k", mod)
		p.WaitEval(`document.querySelector('[data-testid="palette"]').matches(':modal')`)
		p.Click(tid("palette-close"))
		p.WaitEval(`!document.querySelector('[data-testid="palette"]').open`)
	})

	t.Run("plain hotkey skips text fields", func(t *testing.T) {
		p.MustEval(`document.activeElement.blur(), true`)
		p.Press("/")
		p.WaitEval(`document.activeElement?.dataset.testid === "live-filter"`)
		// Now typing in the field: "/" must reach the input, not the hotkey.
		p.Press("a/b")
		p.WaitEval(`document.querySelector('[data-testid="live-filter"]').value === "a/b"`)
	})

	t.Run("stick to bottom", func(t *testing.T) {
		const box = `document.querySelector('[data-testid="seq-log"]')`
		atBottom := `(b => b.scrollTop + b.clientHeight >= b.scrollHeight - 1)(` + box + `)`
		lines := func() int {
			t.Helper()
			return p.Eval[int](box + `.childElementCount`)
		}
		// Pause polling (the reload above resumed it) so each Refresh adds one line.
		if p.Text(tid("toggle-poll")) == "Pause" {
			p.Click(tid("toggle-poll"))
			p.WaitText(tid("toggle-poll"), "Resume")
		}
		for lines() < 6 {
			n := lines()
			p.Click(tid("refetch"))
			p.WaitEval(box + `.childElementCount > ` + strconv.Itoa(n))
		}
		p.MustEval(box + `.scrollHeight > ` + box + `.clientHeight`)
		p.WaitEval(atBottom)

		// Scrolled up, new lines must not yank the view back down.
		p.MustEval(`(` + box + `.scrollTop = 0, true)`)
		time.Sleep(100 * time.Millisecond) // scroll events are async
		n := lines()
		p.Click(tid("refetch"))
		p.WaitEval(box + `.childElementCount > ` + strconv.Itoa(n))
		p.MustEval(box + `.scrollTop === 0`)

		// Back at the bottom it follows again.
		p.MustEval(`(` + box + `.scrollTop = 1e9, true)`)
		time.Sleep(100 * time.Millisecond)
		n = lines()
		p.Click(tid("refetch"))
		p.WaitEval(box + `.childElementCount > ` + strconv.Itoa(n))
		p.WaitEval(atBottom)
	})

	t.Run("pointer offsets", func(t *testing.T) {
		p.WaitText(tid("pad-width"), "width=200")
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
