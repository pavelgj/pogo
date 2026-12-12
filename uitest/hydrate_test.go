package uitest_test

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestHydrationPatchesAttributes(t *testing.T) {
	view := func(theme string, active bool) ui.Node {
		items := []ui.Item{ui.Data("testid", "link"), ui.Class("nav")}
		if active {
			items = append(items, ui.Attr("aria-current", "page"))
		}
		return ui.Div(ui.Data("theme", theme),
			ui.Nav(ui.A(append(items, ui.Text("Home"))...)),
			ui.Input(ui.Data("testid", "name"), ui.Value("client")),
			ui.Select(ui.Value("b"), ui.Option(ui.Value("a"), ui.Text("A")), ui.Option(ui.Value("b"), ui.Text("B"))),
		)
	}

	// Server and client agree: nothing to report.
	if got := uitest.Hydrate(view("dark", true)).HydrationMismatches(); len(got) != 0 {
		t.Fatalf("matching render reported mismatches: %q", got)
	}

	// The server rendered another theme and an active link; the client didn't.
	s := uitest.HydrateHTML(ui.RenderToString(view("light", true)), view("dark", false))
	got := s.HydrationMismatches()
	want := []string{
		`pogo: hydration mismatch at div: data-theme: server "light", client "dark"`,
		`pogo: hydration mismatch at div > nav > a: aria-current: server "page", client (absent)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("mismatches:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if html := s.HTML(); !strings.Contains(html, `data-theme="dark"`) || strings.Contains(html, "aria-current") {
		t.Fatalf("DOM not patched: %s", html)
	}
	// Later renders diff against the patched DOM, so updates keep working.
	s.Update(view("light", true))
	if html := s.HTML(); !strings.Contains(html, `data-theme="light"`) || !strings.Contains(html, `aria-current="page"`) {
		t.Fatalf("update after hydration: %s", html)
	}
}
