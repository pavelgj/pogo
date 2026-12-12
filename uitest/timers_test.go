package uitest_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestUseIntervalWithFakeClock(t *testing.T) {
	clock := uitest.NewClock()
	comp := func(c *ui.Ctx) ui.Node {
		ticks, setTicks := c.UseState(0)
		running, setRunning := c.UseState(true)
		d := time.Second
		if !running {
			d = 0
		}
		// The closure captures this render's ticks; UseInterval always calls the latest one.
		c.UseInterval(d, func() { setTicks(ticks + 1) })
		return ui.Div(
			ui.Span(ui.Data("testid", "ticks"), ui.Textf("%d", ticks)),
			ui.Button(ui.Data("testid", "pause"), ui.OnClick(func() { setRunning(false) })),
		)
	}
	s := uitest.Mount(ui.C0(comp), uitest.WithClock(clock))

	clock.Advance(999 * time.Millisecond)
	if got := s.ByTestID("ticks").Text(); got != "0" {
		t.Fatalf("ticks before 1s = %s", got)
	}
	clock.Advance(3*time.Second + time.Millisecond)
	if got := s.ByTestID("ticks").Text(); got != "4" {
		t.Fatalf("ticks after 4s = %s, want 4", got)
	}
	s.ByTestID("pause").Click()
	if clock.Pending() != 0 {
		t.Fatalf("pausing should stop the interval, %d timers pending", clock.Pending())
	}
	clock.Advance(5 * time.Second)
	if got := s.ByTestID("ticks").Text(); got != "4" {
		t.Fatalf("ticks while paused = %s, want 4", got)
	}
}

func TestUseTimeoutDebounces(t *testing.T) {
	clock := uitest.NewClock()
	comp := func(c *ui.Ctx) ui.Node {
		draft, setDraft := c.UseState("")
		query, setQuery := c.UseState("")
		c.UseTimeout(250*time.Millisecond, func() { setQuery(draft) }, draft)
		return ui.Div(
			ui.Input(ui.Data("testid", "search"), ui.Value(draft), ui.OnInput(setDraft)),
			ui.Span(ui.Data("testid", "query"), ui.Text(query)),
		)
	}
	s := uitest.Mount(ui.C0(comp), uitest.WithClock(clock))
	for i, ch := range []string{"s", "sl", "sle"} {
		s.ByTestID("search").Input(ch)
		clock.Advance(100 * time.Millisecond)
		if got := s.ByTestID("query").Text(); got != "" {
			t.Fatalf("keystroke %d: query = %q before the debounce elapsed", i, got)
		}
	}
	clock.Advance(150 * time.Millisecond)
	if got := s.ByTestID("query").Text(); got != "sle" {
		t.Fatalf("query = %q, want sle", got)
	}
	s.Unmount()
	if clock.Pending() != 0 {
		t.Fatalf("unmount left %d timers", clock.Pending())
	}
}

func TestClockFiresInOrder(t *testing.T) {
	clock := uitest.NewClock()
	var log []string
	comp := func(c *ui.Ctx) ui.Node {
		for _, ms := range []int{300, 100, 200, 100} {
			c.UseTimeout(time.Duration(ms)*time.Millisecond, func() { log = append(log, fmt.Sprint(ms)) })
		}
		return ui.Div()
	}
	uitest.Mount(ui.C0(comp), uitest.WithClock(clock))
	clock.Advance(time.Second)
	if got := fmt.Sprint(log); got != "[100 100 200 300]" {
		t.Fatalf("fire order = %s", got)
	}
}
