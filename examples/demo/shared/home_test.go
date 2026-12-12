package shared

import (
	"strings"
	"testing"
	"time"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestCounterComponent(t *testing.T) {
	screen := uitest.Mount(ui.C(Counter, 5))

	if !strings.Contains(screen.Text(), "Count: 5") {
		t.Fatalf("expected initial count 5, got %q", screen.Text())
	}
	if !strings.Contains(screen.Text(), "Doubled (memo): 10") {
		t.Fatalf("expected doubled 10, got %q", screen.Text())
	}

	screen.ByTestID("inc").Click()
	if !strings.Contains(screen.Text(), "Count: 6") {
		t.Fatalf("expected count 6 after increment, got %q", screen.Text())
	}

	screen.ByTestID("dec").Click()
	screen.ByTestID("dec").Click()
	if !strings.Contains(screen.Text(), "Count: 4") {
		t.Fatalf("expected count 4 after two decrements, got %q", screen.Text())
	}

	screen.ByTestID("reset").Click()
	if !strings.Contains(screen.Text(), "Count: 5") {
		t.Fatalf("expected count 5 after reset, got %q", screen.Text())
	}
}

func TestCounterAutoIncrement(t *testing.T) {
	// The fake clock drives UseInterval, so the test is instant and deterministic.
	clock := uitest.NewClock()
	screen := uitest.Mount(ui.C(Counter, 0), uitest.WithClock(clock))

	screen.ByTestID("auto").Click()
	clock.Advance(3 * time.Second)
	if got := screen.ByTag("h2").Text(); got != "Count: 3" {
		t.Fatalf("after 3s: %q, want Count: 3", got)
	}

	// Turning it off stops the timer.
	screen.ByTestID("auto").Click()
	clock.Advance(5 * time.Second)
	if got := screen.ByTag("h2").Text(); got != "Count: 3" {
		t.Fatalf("after pausing: %q, want Count: 3", got)
	}
	if n := clock.Pending(); n != 0 {
		t.Fatalf("%d timers still pending", n)
	}
}

func TestCounterSSRAndHydration(t *testing.T) {
	node := ui.C(Counter, 10)
	html := ui.RenderToString(node)
	if !strings.Contains(html, "Count: 10") {
		t.Fatalf("SSR HTML missing count: %s", html)
	}

	// Hydrate directly from the SSR output in pure Go and verify interactivity.
	screen := uitest.Hydrate(node)
	screen.ByTestID("inc").Click()
	if !strings.Contains(screen.Text(), "Count: 11") {
		t.Fatalf("expected count 11 after hydrating and clicking inc, got %q", screen.Text())
	}
}
