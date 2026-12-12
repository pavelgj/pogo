package shared

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

var testProps = VotesProps{
	Labels: []string{"Red", "Blue", "Yellow"},
	Votes:  []float64{12, 19, 3},
}

func TestSSRRendersPlaceholderCanvas(t *testing.T) {
	html := ui.RenderToString(ui.C(VotesPage, testProps))
	for _, want := range []string{
		`<canvas aria-label="Votes per color" role="img"></canvas>`,
		"Loading chart...",
		"Total: 34 votes",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("SSR output is missing %q:\n%s", want, html)
		}
	}
}

// Native uitest never loads Chart.js (jsi hooks are inert off-browser), so this covers
// the Go side of the page: the type toggle and resetting state.
func TestTypeToggleAndReset(t *testing.T) {
	screen := uitest.Hydrate(ui.C(VotesPage, testProps))

	if got := screen.ByTestID("type-bar").Attr("aria-pressed"); got != "true" {
		t.Fatalf("bar pressed = %q, want true", got)
	}
	screen.ByTestID("type-doughnut").Click()
	if screen.ByTestID("type-doughnut").Attr("aria-pressed") != "true" ||
		screen.ByTestID("type-bar").Attr("aria-pressed") != "false" {
		t.Fatal("doughnut should be the only pressed type")
	}
	if !strings.Contains(screen.Text(), "Loading chart...") {
		t.Fatal("chart should stay in its loading state without a browser")
	}

	screen.ByTestID("reset").Click()
	if got := screen.ByTestID("status").Text(); got != "Votes reset." {
		t.Fatalf("status = %q", got)
	}
	if got := screen.ByTestID("total").Text(); got != "Total: 34 votes" {
		t.Fatalf("total = %q", got)
	}
}
