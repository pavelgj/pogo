package shared

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

type StatsReq struct {
	Sort string `json:"sort"`
}

// Stats echoes the requested sort; Seq counts server calls, so tests can see polls.
type Stats struct {
	Sort string `json:"sort"`
	Seq  int    `json:"seq"`
}

type LiveProps struct {
	Stats      Stats `json:"stats"`
	LoaderRuns int   `json:"loaderRuns"` // shallow navigations must not bump this
}

var (
	// GET: the request travels as ?q=<json>, so polls are plain cacheable URLs.
	StatsRPC  = rpc.Define[StatsReq, Stats]("GET", "/api/stats")
	LiveRoute = app.DefineRoute("/live", "Live", LivePage)
)

const livePollInterval = 200 * time.Millisecond

// LivePage covers the "dashboard" toolkit: a polled UseQuery seeded with loader
// data, sort kept in the URL via shallow Replace, global hotkeys, a native modal
// palette, a stick-to-bottom log, element measurement and pointer coordinates.
func LivePage(c *ui.Ctx, props LiveProps) ui.Node {
	router := app.UseRouter(c)
	sort := router.Query.Get("sort")
	if sort == "" {
		sort = "name"
	}
	polling, setPolling := c.UseState(true)
	paletteOpen, setPaletteOpen := c.UseState(false)
	filter := c.UseDOMRef()

	// Global shortcuts: "mod" is Cmd on Apple keyboards and Ctrl elsewhere.
	// "/" is ignored while typing in a field, so it can still be typed there.
	c.UseHotkey("mod+k", func() { setPaletteOpen(true) })
	c.UseHotkey("/", filter.Focus)

	interval, pollLabel := time.Duration(0), "Resume"
	if polling {
		interval, pollLabel = livePollInterval, "Pause"
	}
	// Initial skips the first fetch, but only applies while the request matches
	// what the loader rendered (the server reads the same ?sort).
	stats := rpc.UseQuery(c, StatsRPC, StatsReq{Sort: sort},
		rpc.QueryOptions[Stats]{Initial: &props.Stats, Interval: interval})
	// Overrides the route title while mounted; Layout's template still applies,
	// and navigating away restores the next route's title.
	app.UseTitle(c, fmt.Sprintf("Live #%d", stats.Data.Seq))

	sortButton := func(s string) ui.Node {
		return ui.Button(ui.Data("testid", "sort-"+s),
			ui.IfItem(s == sort, ui.Class("active")),
			ui.OnClick(func() { router.Replace(router.Query.With("sort", s).String(), app.Shallow()) }),
			ui.Text(s))
	}

	return ui.Section(ui.Class("stack"), ui.Data("testid", "live"),
		// Deliberate hydration mismatch: SSR renders "server", the client "client".
		// Hydration patches the attribute, so tests can check it reads "client".
		ui.Data("render", renderSide()),
		ui.H1(ui.Text("Live")),
		ui.P(ui.Data("testid", "live-seq"), ui.Text("seq="+strconv.Itoa(stats.Data.Seq))),
		ui.P(ui.Data("testid", "live-sort"), ui.Text("sort="+stats.Data.Sort)),
		ui.P(ui.Data("testid", "live-loader-runs"), ui.Text("loaderRuns="+strconv.Itoa(props.LoaderRuns))),
		ui.If(stats.Err != nil, ui.P(ui.Data("testid", "live-error"), ui.Text(fmt.Sprint(stats.Err)))),
		ui.Div(ui.Class("row"),
			sortButton("name"), sortButton("cpu"), sortButton("mem"),
			ui.Button(ui.Data("testid", "toggle-poll"), ui.OnClick(func() { setPolling(!polling) }),
				ui.Text(pollLabel)),
			ui.Button(ui.Data("testid", "refetch"), ui.OnClick(stats.Refetch), ui.Text("Refresh")),
		),
		ui.Progress(ui.Max("10"), ui.Value(strconv.Itoa(stats.Data.Seq%10))),
		ui.Input(ui.Data("testid", "live-filter"), ui.AttachRef(filter), ui.Type("search"),
			ui.Placeholder("Filter (press /)")),
		ui.P(ui.Text("Press "), ui.Kbd(ui.Text("Ctrl")), ui.Text("/"), ui.Kbd(ui.Text("Cmd")), ui.Text("+"),
			ui.Kbd(ui.Text("K")), ui.Text(" for the palette.")),
		ui.C(Palette, PaletteProps{Open: paletteOpen, SetOpen: setPaletteOpen}),
		ui.C(SeqLog, stats.Data.Seq),
		ui.Details(ui.Open(true),
			ui.Summary(ui.Text("Pointer pad")),
			ui.C0(PointerPad),
		),
	)
}

type PaletteProps struct {
	Open    bool
	SetOpen func(bool)
}

// Palette is a native modal: ShowModal gives focus trapping, ::backdrop,
// Escape to close and focus restore on close for free. The dialog stays
// mounted; state drives it through an effect, and "close" (Escape or Close)
// syncs the state back.
func Palette(c *ui.Ctx, p PaletteProps) ui.Node {
	dlg := c.UseDOMRef()
	c.UseEffect(func() func() {
		if p.Open {
			dlg.ShowModal()
		} else {
			dlg.Close()
		}
		return nil
	}, p.Open)
	// data-open mirrors the state (not the DOM) so tests can wait for the
	// close event to sync it: the event is a queued task and a fast enough
	// keypress can land before it.
	return ui.Dialog(ui.Data("testid", "palette"), ui.Data("open", strconv.FormatBool(p.Open)), ui.AttachRef(dlg),
		ui.On("close", func(ui.Event) { p.SetOpen(false) }),
		// showModal focuses the autofocus element inside the dialog.
		ui.Input(ui.Data("testid", "palette-input"), ui.Type("search"), ui.AutoFocus(true),
			ui.Placeholder("Jump to...")),
		ui.Button(ui.Data("testid", "palette-close"), ui.OnClick(func() { p.SetOpen(false) }), ui.Text("Close")),
	)
}

const seqLogMax = 50

// SeqLog appends a line per poll and sticks to the bottom unless the user
// scrolled up to read, the usual chat or log tail behavior.
func SeqLog(c *ui.Ctx, seq int) ui.Node {
	lines, setLines := c.UseStateFunc[[]int](nil)
	box := c.UseDOMRef()
	follow := c.UseRef(true)
	c.UseEffect(func() func() {
		setLines(func(prev []int) []int {
			next := append(slices.Clone(prev), seq)
			return next[max(0, len(next)-seqLogMax):]
		})
		return nil
	}, seq)
	c.UseEffect(func() func() {
		if follow.Current {
			box.SetScrollTop(box.ScrollHeight())
		}
		return nil
	}, lines)

	items := []ui.Item{
		ui.Data("testid", "seq-log"), ui.AttachRef(box),
		ui.Style("height:4.5em;overflow-y:auto;font-family:monospace"),
		ui.On("scroll", func(ui.Event) {
			follow.Current = box.ScrollTop()+box.ClientHeight() >= box.ScrollHeight()-1
		}),
	}
	for _, n := range lines {
		items = append(items, ui.Div(ui.Text("seq="+strconv.Itoa(n))))
	}
	return ui.Div(items...)
}

// PointerPad reports pointer offsets and its measured width (ClientWidth is
// what a chart needs to map pointer x to a data index).
func PointerPad(c *ui.Ctx) ui.Node {
	pad := c.UseDOMRef()
	pos, setPos := c.UseState("")
	width, setWidth := c.UseState(0.0)
	c.UseEffect(func() func() {
		setWidth(pad.ClientWidth())
		return nil
	})
	return ui.Fragment(
		ui.Div(ui.Data("testid", "pad"), ui.AttachRef(pad), ui.Style("width:200px;height:100px;background:#8884"),
			ui.On("mousemove", func(e ui.Event) {
				setPos(fmt.Sprintf("%.0f,%.0f", e.OffsetX, e.OffsetY))
			})),
		ui.P(ui.Data("testid", "pad-pos"), ui.Text(pos)),
		ui.P(ui.Data("testid", "pad-width"), ui.Textf("width=%.0f", width)),
	)
}

func renderSide() string {
	if runtime.GOOS == "js" {
		return "client"
	}
	return "server"
}
