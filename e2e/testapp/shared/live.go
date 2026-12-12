package shared

import (
	"fmt"
	"runtime"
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
	LiveRoute = app.DefineRoute("/live", "Live - testapp", LivePage)
)

const livePollInterval = 200 * time.Millisecond

// LivePage covers the "dashboard" toolkit: a polled UseQuery seeded with loader
// data, sort kept in the URL via shallow Replace, a Ctrl/Cmd+K palette that
// autofocuses on mount, and pointer coordinates.
func LivePage(c *ui.Ctx, props LiveProps) ui.Node {
	router := app.UseRouter(c)
	sort := router.Query.Get("sort")
	if sort == "" {
		sort = "name"
	}
	polling, setPolling := c.UseState(true)
	paletteOpen, setPaletteOpen := c.UseState(false)
	pos, setPos := c.UseState("")

	interval, pollLabel := time.Duration(0), "Resume"
	if polling {
		interval, pollLabel = livePollInterval, "Pause"
	}
	// Initial skips the first fetch, but only applies while the request matches
	// what the loader rendered (the server reads the same ?sort).
	stats := rpc.UseQuery(c, StatsRPC, StatsReq{Sort: sort},
		rpc.QueryOptions[Stats]{Initial: &props.Stats, Interval: interval})

	sortButton := func(s string) ui.Node {
		return ui.Button(ui.Data("testid", "sort-"+s),
			ui.IfItem(s == sort, ui.Class("active")),
			ui.OnClick(func() { router.Replace(router.Query.With("sort", s).String(), app.Shallow()) }),
			ui.Text(s))
	}

	return ui.Section(ui.Class("stack"), ui.Data("testid", "live"),
		// Keyboard events need focus inside this element; a real app would listen on
		// document (see the jsi package) for a truly global shortcut.
		ui.TabIndex(-1),
		ui.OnKeyDownEvent(func(e ui.Event) {
			if e.Key == "k" && (e.CtrlKey || e.MetaKey) {
				e.PreventDefault()
				setPaletteOpen(true)
			}
			if e.Key == "Escape" {
				setPaletteOpen(false)
			}
		}),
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
		ui.P(ui.Text("Press "), ui.Kbd(ui.Text("Ctrl")), ui.Text("+"), ui.Kbd(ui.Text("K")), ui.Text(" for the palette.")),
		ui.If(paletteOpen, ui.Dialog(ui.Open(true), ui.Data("testid", "palette"),
			// AutoFocus focuses on client mount, not just on page load.
			ui.Input(ui.Data("testid", "palette-input"), ui.Type("search"), ui.AutoFocus(true),
				ui.Placeholder("Jump to...")),
		)),
		ui.Details(ui.Open(true),
			ui.Summary(ui.Text("Pointer pad")),
			ui.Div(ui.Data("testid", "pad"), ui.Style("width:200px;height:100px;background:#8884"),
				ui.On("mousemove", func(e ui.Event) {
					setPos(fmt.Sprintf("%.0f,%.0f", e.OffsetX, e.OffsetY))
				})),
			ui.P(ui.Data("testid", "pad-pos"), ui.Text(pos)),
		),
	)
}

func renderSide() string {
	if runtime.GOOS == "js" {
		return "client"
	}
	return "server"
}
