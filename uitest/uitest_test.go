package uitest_test

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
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
	s.ByTestID("input").Input("hello pogo")
	if got := s.ByTestID("input").Value(); got != "hello pogo" {
		t.Fatalf("input value = %q, want hello pogo", got)
	}
	s.ByTestID("form").Submit()
	if got := s.ByTestID("out").Text(); got != "hello pogo" {
		t.Fatalf("submitted = %q, want hello pogo", got)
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

func TestSVGNamespaceAndUnsafeHTML(t *testing.T) {
	node := ui.Div(
		ui.Svg(ui.ViewBox("0 0 24 24"), ui.Path(ui.D("M0 0L24 24"))),
		ui.Div(ui.Data("testid", "raw"), ui.UnsafeHTML("<strong>bold</strong>")),
	)
	html := ui.RenderToString(node)
	if !strings.Contains(html, `<svg viewBox="0 0 24 24"><path d="M0 0L24 24"></path></svg>`) {
		t.Fatalf("unexpected SVG SSR: %s", html)
	}
	if !strings.Contains(html, `<strong>bold</strong>`) {
		t.Fatalf("expected unescaped UnsafeHTML in SSR: %s", html)
	}

	s := uitest.Mount(node)
	if ns := s.ByTag("svg").Namespace(); ns != ui.SVGNamespace {
		t.Fatalf("svg ns = %q, want %q", ns, ui.SVGNamespace)
	}
	if ns := s.ByTag("path").Namespace(); ns != ui.SVGNamespace {
		t.Fatalf("path ns = %q, want %q", ns, ui.SVGNamespace)
	}
	if got := s.ByTestID("raw").Text(); got != "bold" {
		t.Fatalf("raw text = %q, want bold", got)
	}

	h := uitest.Hydrate(node)
	for _, tag := range []string{"svg", "path"} {
		if ns := h.ByTag(tag).Namespace(); ns != ui.SVGNamespace {
			t.Fatalf("hydrated %s ns = %q, want %q", tag, ns, ui.SVGNamespace)
		}
	}
}

func TestTextAreaAndSelectSSRAndChange(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		role, setRole := c.UseState("eng")
		return ui.Div(
			ui.TextArea(ui.Data("testid", "notes"), ui.Value("\nline1\nline2 <b>")),
			ui.Select(
				ui.Data("testid", "role"),
				ui.Value(role),
				ui.OnChange(setRole),
				ui.Option(ui.Value("pm"), ui.Text("PM")),
				ui.Option(ui.Value("eng"), ui.Text("Engineer")),
			),
			ui.Span(ui.Data("testid", "out"), ui.Text(role)),
		)
	}

	html := ui.RenderToString(ui.C0(comp))
	for _, want := range []string{
		`<textarea data-testid="notes">` + "\n\nline1\nline2 &lt;b&gt;</textarea>",
		`<select data-testid="role">`,
		`<option value="pm">PM</option><option selected value="eng">Engineer</option>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("SSR missing %q in:\n%s", want, html)
		}
	}

	s := uitest.Hydrate(ui.C0(comp))
	if got := s.ByTestID("notes").Value(); got != "\nline1\nline2 <b>" {
		t.Fatalf("textarea value = %q", got)
	}
	if got := s.ByTestID("role").Value(); got != "eng" {
		t.Fatalf("select value = %q, want eng", got)
	}
	s.ByTestID("role").Change("pm")
	if got := s.ByTestID("out").Text(); got != "pm" {
		t.Fatalf("after Change: out = %q, want pm", got)
	}
}

func TestErrorBoundarySSRAndStatePanic(t *testing.T) {
	boom := func(c *ui.Ctx, crashNow bool) ui.Node {
		crash, setCrash := c.UseState(crashNow)
		if crash {
			panic("kaboom")
		}
		return ui.Button(ui.Data("testid", "boom"), ui.OnClick(func() { setCrash(true) }), ui.Text("Crash"))
	}
	fallback := func(err any) ui.Node {
		return ui.Div(ui.Data("testid", "fb"), ui.Textf("Caught: %v", err))
	}

	// SSR recovery.
	ssr := ui.RenderToString(ui.ErrorBoundary(fallback, ui.C(boom, true)))
	if !strings.Contains(ssr, "Caught: kaboom") {
		t.Fatalf("expected SSR error boundary fallback, got %s", ssr)
	}

	// Client state-triggered panic recovery.
	s := uitest.Mount(ui.ErrorBoundary(fallback, ui.C(boom, false)))
	s.ByTestID("boom").Click()
	if got := s.ByTestID("fb").Text(); got != "Caught: kaboom" {
		t.Fatalf("expected runtime fallback, got %q", got)
	}
}

func TestDOMRefFocusAndUnmount(t *testing.T) {
	var captured *ui.DOMRef
	comp := func(c *ui.Ctx) ui.Node {
		ref := c.UseDOMRef()
		captured = ref
		return ui.Div(
			ui.Input(ui.Data("testid", "inp"), ui.AttachRef(ref)),
			ui.Button(ui.Data("testid", "foc"), ui.OnClick(func() { ref.Focus() }), ui.Text("Focus")),
		)
	}
	s := uitest.Mount(ui.C0(comp))
	if !captured.IsMounted() {
		t.Fatal("expected DOMRef to be mounted")
	}
	s.ByTestID("foc").Click()
	if !s.ByTestID("inp").IsFocused() {
		t.Fatal("expected input to be focused via DOMRef.Focus()")
	}
	s.Unmount()
	if captured.IsMounted() {
		t.Fatal("expected DOMRef to clear on unmount")
	}
}
