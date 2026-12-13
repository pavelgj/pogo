package uitest_test

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestScopedQueries(t *testing.T) {
	var deleted []string
	row := func(name string) ui.Node {
		return ui.Li(ui.Data("testid", "row"),
			ui.Span(ui.Text(name)),
			ui.Button(ui.Data("testid", "delete"), ui.OnClick(func() { deleted = append(deleted, name) }), ui.Text("x")),
		)
	}
	s := uitest.Mount(ui.Ul(row("a"), row("b"), row("c")))

	rows := s.AllByTestID("row")
	if len(rows) != 3 {
		t.Fatalf("AllByTestID(row) = %d elements, want 3", len(rows))
	}
	rows[1].ByTestID("delete").Click()
	if strings.Join(deleted, ",") != "b" {
		t.Fatalf("deleted = %v, want [b]", deleted)
	}
	if got := rows[2].ByTag("span").Text(); got != "c" {
		t.Fatalf("scoped ByTag = %q, want c", got)
	}
	if rows[0].QueryByTestID("row") != nil {
		t.Fatal("scoped query must not match the element itself or siblings")
	}
	if got := len(rows[0].AllByTestID("delete")); got != 1 {
		t.Fatalf("scoped AllByTestID(delete) = %d, want 1", got)
	}

	defer func() {
		msg, _ := recover().(string)
		if !strings.Contains(msg, `data-testid="missing"`) || strings.Contains(msg, "<ul") {
			t.Fatalf("panic should name the query and show only the scope's HTML, got %q", msg)
		}
	}()
	rows[0].ByTestID("missing")
}

func TestDispatchCarriesModifiersAndCoordinates(t *testing.T) {
	var got ui.Event
	prevented := false
	s := uitest.Mount(ui.Div(
		ui.Data("testid", "box"),
		ui.OnKeyDownEvent(func(e ui.Event) {
			e.PreventDefault() // no-op on a dispatched event, must not panic
			prevented = e.MetaKey && e.Key == "k"
		}),
		ui.On("mousemove", func(e ui.Event) { got = e }),
	))
	box := s.ByTestID("box")
	box.Dispatch(ui.Event{Type: "keydown", Key: "k", MetaKey: true})
	if !prevented {
		t.Fatal("OnKeyDownEvent did not receive Key and MetaKey")
	}
	box.Dispatch(ui.Event{Type: "mousemove", OffsetX: 40, OffsetY: 12})
	if got.OffsetX != 40 || got.OffsetY != 12 {
		t.Fatalf("mousemove offsets = (%v, %v), want (40, 12)", got.OffsetX, got.OffsetY)
	}
}

func TestAutoFocusOnClientMount(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		open, setOpen := c.UseState(false)
		if !open {
			return ui.Button(ui.Data("testid", "open"), ui.OnClick(func() { setOpen(true) }))
		}
		return ui.Form(
			ui.Input(ui.Data("testid", "first"), ui.AutoFocus(true)),
			ui.Input(ui.Data("testid", "second"), ui.AutoFocus(true)),
		)
	}
	s := uitest.Mount(ui.C0(comp))
	s.ByTestID("open").Click()
	if !s.ByTestID("first").IsFocused() {
		t.Fatal("first autofocus element should be focused after it mounts")
	}

	// Hydration leaves focus to the browser, which already handled the SSR attribute.
	h := uitest.Hydrate(ui.Input(ui.Data("testid", "in"), ui.AutoFocus(true)))
	if h.ByTestID("in").IsFocused() {
		t.Fatal("hydration should not move focus")
	}
}

func TestHookAfterRenderPanicsClearly(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		c.UseEffect(func() func() {
			return func() { c.UseState(0) } // wrong: hook in a cleanup
		})
		return ui.Div()
	}
	s := uitest.Mount(ui.C0(comp))
	defer func() {
		msg, _ := recover().(string)
		if !strings.Contains(msg, "after the component's render returned") {
			t.Fatalf("unexpected panic: %q", msg)
		}
	}()
	s.Unmount()
}

func TestUseContextAfterRenderPanics(t *testing.T) {
	themeCtx := ui.NewContext("light")
	comp := func(c *ui.Ctx) ui.Node {
		// Wrong: UseContext in a handler would return the render-time value.
		return ui.Button(ui.Data("testid", "b"), ui.OnClick(func() { c.UseContext(themeCtx) }))
	}
	s := uitest.Mount(themeCtx.Provide("dark", ui.C0(comp)))
	defer func() {
		msg, _ := recover().(string)
		if !strings.Contains(msg, "after the component's render returned") {
			t.Fatalf("unexpected panic: %q", msg)
		}
	}()
	s.ByTestID("b").Click()
}

func TestNewBuildersRender(t *testing.T) {
	html := ui.RenderToString(ui.Div(
		ui.Details(ui.Open(true), ui.Summary(ui.Text("More"))),
		ui.Label(ui.HtmlFor("q"), ui.Kbd(ui.Text("K"))),
		ui.Input(ui.ID("q"), ui.Type("range"), ui.Min("0"), ui.Max("10"), ui.Step("2"), ui.TabIndex(-1), ui.AutoComplete("off"), ui.Spellcheck(false)),
		ui.Table(ui.Tfoot(ui.Tr(ui.Td(ui.ColSpan(2))))),
		ui.Svg(ui.Line(ui.X1("0"), ui.Y1("0"), ui.X2("1"), ui.Y2("1"), ui.VectorEffect("non-scaling-stroke")), ui.SvgText(ui.TextAnchor("end"), ui.Text("t"))),
	))
	for _, want := range []string{
		`<details open=""><summary>More</summary></details>`,
		`<label for="q"><kbd>K</kbd></label>`,
		`<input autocomplete="off" id="q" max="10" min="0" spellcheck="false" step="2" tabindex="-1" type="range">`,
		`<td colspan="2">`,
		`<line vector-effect="non-scaling-stroke" x1="0" x2="1" y1="0" y2="1">`,
		`<text text-anchor="end">t</text>`,
	} { // SSR sorts attributes by name
		if !strings.Contains(html, want) {
			t.Errorf("missing %s in\n%s", want, html)
		}
	}
}
