package uitest_test

import (
	"strings"
	"testing"

	"goui/ui"
	"goui/uitest"
)

func TestHooksAndBatching(t *testing.T) {
	renders := 0
	effectRuns := 0
	cleanups := 0

	comp := func(c *ui.Ctx) ui.Node {
		renders++
		a, setA := c.UseState(1)
		b, setB := c.UseState(10)
		ref := c.UseRef("init")

		c.UseEffect(func() func() {
			effectRuns++
			return func() { cleanups++ }
		}, a)

		return ui.Div(
			ui.Span(ui.Data("testid", "sum"), ui.Textf("%d:%s", a+b, ref.Current)),
			ui.Button(
				ui.Data("testid", "both"),
				ui.OnClick(func() {
					ref.Current = "updated"
					setA(a + 1)
					setB(b + 10)
				}),
				ui.Text("Update Both"),
			),
		)
	}

	s := uitest.Mount(ui.C0(comp))
	if renders != 1 || effectRuns != 1 || cleanups != 0 {
		t.Fatalf("after mount: renders=%d effects=%d cleanups=%d", renders, effectRuns, cleanups)
	}
	if got := s.ByTestID("sum").Text(); got != "11:init" {
		t.Fatalf("initial sum = %q, want 11:init", got)
	}

	// Both setState calls inside one click handler should batch into a single re-render.
	s.ByTestID("both").Click()
	if renders != 2 {
		t.Fatalf("expected 2 total renders after batched click, got %d", renders)
	}
	if effectRuns != 2 || cleanups != 1 {
		t.Fatalf("after update: effects=%d cleanups=%d", effectRuns, cleanups)
	}
	if got := s.ByTestID("sum").Text(); got != "22:updated" {
		t.Fatalf("updated sum = %q, want 22:updated", got)
	}

	s.Unmount()
	if cleanups != 2 {
		t.Fatalf("expected cleanup on unmount, cleanups=%d", cleanups)
	}
}

func TestKeyedListPreservesChildState(t *testing.T) {
	row := func(c *ui.Ctx, label string) ui.Node {
		clicks, setClicks := c.UseState(0)
		return ui.Li(
			ui.Span(ui.Textf("%s:%d", label, clicks)),
			ui.Button(
				ui.Data("testid", "btn-"+label),
				ui.OnClick(func() { setClicks(clicks + 1) }),
				ui.Text("+"),
			),
		)
	}

	list := func(c *ui.Ctx) ui.Node {
		items, setItems := c.UseState([]string{"a", "b", "c"})
		return ui.Div(
			ui.Button(
				ui.Data("testid", "reverse"),
				ui.OnClick(func() { setItems([]string{"c", "b", "a"}) }),
				ui.Text("Reverse"),
			),
			ui.Ul(
				ui.Map(items, func(item string, _ int) ui.Node {
					return ui.Keyed(item, ui.C(row, item))
				}),
			),
		)
	}

	s := uitest.Mount(ui.C0(list))
	s.ByTestID("btn-b").Click()
	s.ByTestID("btn-b").Click()

	s.ByTestID("reverse").Click()

	lis := s.AllByTag("li")
	if len(lis) != 3 {
		t.Fatalf("expected 3 items, got %d", len(lis))
	}
	// Order reversed, AND item "b" kept its local hook state (clicks=2)!
	if !strings.HasPrefix(lis[0].Text(), "c:0") ||
		!strings.HasPrefix(lis[1].Text(), "b:2") ||
		!strings.HasPrefix(lis[2].Text(), "a:0") {
		t.Fatalf("unexpected list order/state: %q, %q, %q", lis[0].Text(), lis[1].Text(), lis[2].Text())
	}
}

func TestContextPropagationSSRAndClient(t *testing.T) {
	themeCtx := ui.NewContext("light")

	child := func(c *ui.Ctx) ui.Node {
		theme := c.UseContext(themeCtx)
		return ui.Span(ui.Data("testid", "theme"), ui.Text(theme))
	}

	tree := themeCtx.Provide("dark", ui.Div(ui.C0(child)))

	if html := ui.RenderToString(tree); !strings.Contains(html, "dark") {
		t.Fatalf("SSR missing context value: %s", html)
	}

	s := uitest.Hydrate(tree)
	if got := s.ByTestID("theme").Text(); got != "dark" {
		t.Fatalf("hydrated theme = %q, want dark", got)
	}
}

func TestControlledInputAndForm(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		text, setText := c.UseState("")
		submitted, setSubmitted := c.UseState("")
		return ui.Form(
			ui.Data("testid", "form"),
			ui.OnSubmit(func() {
				setSubmitted(text)
				setText("")
			}),
			ui.Input(
				ui.Data("testid", "input"),
				ui.Value(text),
				ui.OnInput(setText),
			),
			ui.Span(ui.Data("testid", "out"), ui.Text(submitted)),
		)
	}

	s := uitest.Hydrate(ui.C0(comp))
	s.ByTestID("input").Input("hello goui")
	if got := s.ByTestID("input").Value(); got != "hello goui" {
		t.Fatalf("input value = %q, want hello goui", got)
	}
	s.ByTestID("form").Submit()
	if got := s.ByTestID("out").Text(); got != "hello goui" {
		t.Fatalf("submitted = %q, want hello goui", got)
	}
	if got := s.ByTestID("input").Value(); got != "" {
		t.Fatalf("expected input cleared after submit, got %q", got)
	}
}

func TestKeyedSwapPrependInsertAndDelete(t *testing.T) {
	render := func(items []string) ui.Node {
		return ui.Ul(
			ui.Map(items, func(it string, _ int) ui.Node {
				return ui.Li(ui.Key(it), ui.Text(it))
			}),
		)
	}
	texts := func(s *uitest.Screen) string {
		lis := s.AllByTag("li")
		out := make([]string, len(lis))
		for i, li := range lis {
			out[i] = li.Text()
		}
		return strings.Join(out, ",")
	}

	s := uitest.Mount(render([]string{"a", "b", "c", "d", "e"}))
	// Swap 1 and 3
	s.Update(render([]string{"a", "d", "c", "b", "e"}))
	if got := texts(s); got != "a,d,c,b,e" {
		t.Fatalf("after swap: got %q", got)
	}
	// Prepend
	s.Update(render([]string{"z", "a", "d", "c", "b", "e"}))
	if got := texts(s); got != "z,a,d,c,b,e" {
		t.Fatalf("after prepend: got %q", got)
	}
	// Insert in middle + delete
	s.Update(render([]string{"z", "a", "mid", "c", "e"}))
	if got := texts(s); got != "z,a,mid,c,e" {
		t.Fatalf("after middle insert/delete: got %q", got)
	}
}
