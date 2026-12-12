package shared

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestCounterTurnsRedBelowZero(t *testing.T) {
	screen := uitest.Mount(ui.C(Counter, 0))
	count := screen.ByTestID("count")
	if strings.Contains(count.Attr("class"), "text-red-500") {
		t.Fatalf("zero should not be red: %q", count.Attr("class"))
	}

	screen.ByTestID("dec").Click()
	count = screen.ByTestID("count")
	if count.Text() != "-1" || !strings.Contains(count.Attr("class"), "text-red-500") {
		t.Fatalf("want red -1, got %q with class %q", count.Text(), count.Attr("class"))
	}
}

func TestPlanPickerHighlightsSelection(t *testing.T) {
	plans := []Plan{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}}
	screen := uitest.Hydrate(ui.C(PlanPicker, plans))

	screen.ByTestID("plan-b").Click()
	if got := screen.ByTestID("status").Text(); got != "Selected: B" {
		t.Fatalf("status = %q", got)
	}
	if !strings.Contains(screen.ByTestID("plan-b").Attr("class"), "ring-brand-500") {
		t.Fatal("selected plan should have the ring classes")
	}
	if strings.Contains(screen.ByTestID("plan-a").Attr("class"), "ring-brand-500") {
		t.Fatal("unselected plan should not have the ring classes")
	}
}
