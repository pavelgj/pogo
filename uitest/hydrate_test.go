package uitest_test

import (
	"slices"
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

func TestUseHydrated(t *testing.T) {
	var seen []bool
	clock := func(c *ui.Ctx, _ struct{}) ui.Node {
		hydrated := c.UseHydrated()
		seen = append(seen, hydrated)
		label := "--:--"
		if hydrated {
			label = "12:34"
		}
		return ui.Span(ui.Data("testid", "clock"), ui.Text(label))
	}
	page := func(c *ui.Ctx, _ struct{}) ui.Node {
		open, setOpen := c.UseState(false)
		return ui.Div(
			ui.C(clock, struct{}{}),
			ui.Button(ui.Data("testid", "open"), ui.OnClick(func() { setOpen(true) }), ui.Text("open")),
			ui.If(open, ui.Div(ui.Data("testid", "later"), ui.C(clock, struct{}{}))),
		)
	}
	root := ui.C(page, struct{}{})

	// SSR renders the placeholder.
	ssr := ui.RenderToString(root)
	if !strings.Contains(ssr, "--:--") || strings.Contains(ssr, "12:34") {
		t.Fatalf("SSR: %s", ssr)
	}

	// Hydration renders false (matching the server), then the effect re-renders with true.
	seen = nil
	s := uitest.HydrateHTML(ssr, root)
	if got := s.HydrationMismatches(); len(got) != 0 {
		t.Fatalf("mismatches: %q", got)
	}
	if len(seen) != 2 || seen[0] || !seen[1] {
		t.Fatalf("hydrate renders = %v, want [false true]", seen)
	}
	if got := s.ByTestID("clock").Text(); got != "12:34" {
		t.Fatalf("after hydration: %q", got)
	}

	// A component mounted after hydration is true on its first render.
	seen = nil
	s.ByTestID("open").Click()
	if got := s.ByTestID("later").Text(); got != "12:34" {
		t.Fatalf("client-mounted: %q", got)
	}
	if len(seen) == 0 || !seen[len(seen)-1] || slices.Contains(seen, false) {
		t.Fatalf("client-mounted renders = %v, want all true", seen)
	}

	// A plain client mount never renders false.
	seen = nil
	uitest.Mount(root)
	if !slices.Equal(seen, []bool{true}) {
		t.Fatalf("mount renders = %v, want [true]", seen)
	}
}
