package shared

import (
	"fmt"
	"slices"

	"github.com/pavelgj/pogo/examples/chartjs/chart"
	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
)

var chartTypes = []chart.Type{chart.Bar, chart.Line, chart.Doughnut}

// VotesPage is the Chart.js getting-started bar chart, driven by Go state: clicking a
// bar votes for it, and the tooltip text is computed in Go.
func VotesPage(c *ui.Ctx, p VotesProps) ui.Node {
	votes, setVotes := c.UseStateFunc(p.Votes)
	kind, setKind := c.UseState(chart.Bar)
	status, setStatus := c.UseState("Click a bar to vote for it.")

	total := 0.0
	for _, v := range votes {
		total += v
	}

	return ui.Main(ui.Class("page"),
		ui.H1(ui.Text("pogo + Chart.js")),
		ui.P(ui.Class("muted"), ui.Text("A typed Go wrapper around Chart.js, loaded from its CDN with pogo/jsi.")),

		ui.Div(ui.Class("toolbar"), ui.Role("group"), ui.Aria("label", "Chart type"),
			ui.Map(chartTypes, func(t chart.Type, _ int) ui.Node {
				return ui.Button(
					ui.Key(string(t)),
					ui.Class("btn"),
					ui.Data("testid", "type-"+string(t)),
					ui.Aria("pressed", fmt.Sprint(t == kind)),
					ui.OnClick(func() { setKind(t) }),
					ui.Text(string(t)),
				)
			}),
		),

		ui.Div(ui.Class("card"),
			ui.C(chart.Chart, chart.Props{
				Type: kind,
				Data: chart.Data{
					Labels: p.Labels,
					Datasets: []chart.Dataset{{
						Label:       "# of Votes",
						Data:        votes,
						BorderWidth: 1,
					}},
				},
				Options: options(kind),
				Label:   "Votes per color",
				OnClick: func(pt chart.Point) {
					setVotes(func(v []float64) []float64 {
						next := slices.Clone(v) // new slice so the chart's Data dep changes
						next[pt.Index]++
						return next
					})
					setStatus(fmt.Sprintf("Voted for %s (%g votes).", pt.Label, pt.Value+1))
				},
				TooltipLabel: func(pt chart.Point) string {
					return fmt.Sprintf("%g votes (%.0f%%)", pt.Value, 100*pt.Value/total)
				},
			}),
		),

		ui.P(ui.Data("testid", "status"), ui.Text(status)),
		ui.Div(ui.Class("toolbar"),
			ui.Strong(ui.Data("testid", "total"), ui.Textf("Total: %g votes", total)),
			ui.Button(
				ui.Class("btn"),
				ui.Data("testid", "reset"),
				ui.OnClick(func() {
					setVotes(func([]float64) []float64 { return p.Votes })
					setStatus("Votes reset.")
				}),
				ui.Text("Reset"),
			),
		),
	)
}

// options mirrors the getting-started config. Radial charts get no axes: Chart.js would
// draw a y axis behind a doughnut if one were configured.
func options(t chart.Type) jsi.Obj {
	if t == chart.Doughnut {
		return jsi.Obj{"plugins": jsi.Obj{"legend": jsi.Obj{"position": "right"}}}
	}
	return jsi.Obj{"scales": jsi.Obj{"y": jsi.Obj{"beginAtZero": true}}}
}
