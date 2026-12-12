// Package chart is a typed pogo component around Chart.js (https://www.chartjs.org),
// loaded from its CDN with pogo/jsi. It doubles as the reference recipe for wrapping a
// third-party JS widget:
//
//   - load the library with jsi.UseScript and gate effects on its ready flag;
//   - render an empty <canvas> and hand it over with jsi.Node; Chart.js owns it;
//   - convert typed Go config to plain JS objects (jsi.Obj, slices, primitives);
//   - pass Go callbacks with jsi.UseFunc, including ones that return values to JS;
//   - push prop changes into the live instance instead of re-creating it.
package chart

import (
	"github.com/pavelgj/pogo/jsi"
	"github.com/pavelgj/pogo/ui"
)

// Src is the Chart.js UMD bundle. It is pinned so a new major can't change the API
// under the wrapper. Point it at a vendored copy (e.g. "/public/vendor/chart.umd.min.js")
// for offline or embedded builds.
var Src = "https://cdn.jsdelivr.net/npm/chart.js@4.6.3/dist/chart.umd.min.js"

// Integrity is the Subresource Integrity hash of Src, so a compromised CDN can't swap
// in different code. Update it together with Src, or clear it for a same-origin copy.
var Integrity = "sha384-15+MaZPOQzB6LgzespevqKOM2SRE6r5627BhWsFOtm0OQQS0adbw35Gsmt3mxPVE"

// Type is a Chart.js chart type.
type Type string

const (
	Bar       Type = "bar"
	Line      Type = "line"
	Pie       Type = "pie"
	Doughnut  Type = "doughnut"
	PolarArea Type = "polarArea"
	Radar     Type = "radar"
)

// Data is the chart's labels and series. Changes are applied to the live chart, so
// Chart.js animates from the old values to the new ones.
type Data struct {
	Labels   []string
	Datasets []Dataset
}

// Dataset is one series. Empty color slices fall back to Chart.js's default palette;
// a slice shorter than Data repeats.
type Dataset struct {
	Label           string
	Data            []float64
	BackgroundColor []string
	BorderColor     []string
	BorderWidth     int
}

// Point identifies one data point, with its label and value resolved from Data.
type Point struct {
	DatasetIndex int
	Index        int
	Label        string
	Value        float64
}

// Props configures Chart.
type Props struct {
	Type Type
	Data Data
	// Options is passed to Chart.js as-is (see its docs for the full tree). Use plain
	// values only: the chart is re-created when Options changes (compared deeply), and
	// callbacks belong in the typed fields below.
	Options jsi.Obj
	// Height of the chart box as a CSS length; defaults to 320px. The chart fills the
	// box's width.
	Height string
	// Label is the canvas's accessible name.
	Label string
	// OnClick, if set, runs when a data point is clicked.
	OnClick func(Point)
	// TooltipLabel, if set, renders each tooltip line in Go.
	TooltipLabel func(Point) string
}

// Chart renders a Chart.js chart. During SSR, and until the library loads, it shows a
// placeholder of the final size, so hydration causes no layout shift.
//
//	ui.C(chart.Chart, chart.Props{
//		Type: chart.Bar,
//		Data: chart.Data{
//			Labels:   []string{"Red", "Blue"},
//			Datasets: []chart.Dataset{{Label: "# of Votes", Data: []float64{12, 19}, BorderWidth: 1}},
//		},
//		Options: jsi.Obj{"scales": jsi.Obj{"y": jsi.Obj{"beginAtZero": true}}},
//		OnClick: func(pt chart.Point) { vote(pt.Index) },
//	})
func Chart(c *ui.Ctx, p Props) ui.Node {
	canvas := c.UseDOMRef()
	ready, loadErr := jsi.UseScript(c, Src, jsi.ScriptOptions{Integrity: Integrity})
	inst := c.UseRef(jsi.Value{})

	// UseFunc runs the latest render's closure, so these read current props without the
	// chart being re-created. Values come from p.Data (Go state), not from JS.
	onClick := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		// Chart.js calls onClick(event, activeElements, chart).
		if p.OnClick == nil || len(args) < 2 || args[1].Len() == 0 {
			return nil
		}
		el := args[1].Index(0)
		p.OnClick(p.Data.point(el.Get("datasetIndex").Int(), el.Get("index").Int()))
		return nil
	})
	tooltipLabel := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		ctx := args[0] // Chart.js TooltipItem
		return p.TooltipLabel(p.Data.point(ctx.Get("datasetIndex").Int(), ctx.Get("dataIndex").Int()))
	})
	hasTooltip := p.TooltipLabel != nil

	// Declared before the create effect so that on mount it finds no instance and does
	// nothing; afterwards it runs only when Data changes.
	c.UseEffect(func() func() {
		if !inst.Current.IsUndefined() {
			p.Data.apply(inst.Current.Get("data"))
			inst.Current.Call("update")
		}
		return nil
	}, p.Data)

	c.UseEffect(func() func() {
		if !ready {
			return nil
		}
		opts := jsi.ValueOf(p.Options) // a nil Obj converts to {}
		if opts.Get("maintainAspectRatio").IsUndefined() {
			opts.Set("maintainAspectRatio", false) // fill the sized box instead
		}
		opts.Set("onClick", onClick)
		if hasTooltip {
			child(child(child(opts, "plugins"), "tooltip"), "callbacks").Set("label", tooltipLabel)
		}
		data := jsi.ValueOf(jsi.Obj{"labels": []string{}, "datasets": []any{}})
		p.Data.apply(data)

		inst.Current = jsi.Global().Get("Chart").New(jsi.Node(canvas), jsi.Obj{
			"type":    string(p.Type),
			"data":    data,
			"options": opts,
		})
		return func() {
			inst.Current.Call("destroy")
			inst.Current = jsi.Value{}
		}
	}, ready, p.Type, p.Options, hasTooltip)

	height := p.Height
	if height == "" {
		height = "320px"
	}
	label := p.Label
	if label == "" {
		label = "Chart"
	}
	return ui.Div(
		ui.Class("chart"),
		ui.Style("position:relative;height:"+height),
		// No pogo children or changing attributes: Chart.js sets the canvas size and
		// style itself, and the reconciler leaves attributes it never rendered alone.
		ui.El("canvas", ui.AttachRef(canvas), ui.Role("img"), ui.Aria("label", label)),
		ui.If(loadErr != nil, ui.P(ui.Class("chart-status error"), ui.Text("Could not load Chart.js."))),
		ui.If(!ready && loadErr == nil, ui.P(ui.Class("chart-status"), ui.Text("Loading chart..."))),
	)
}

// apply writes d into a Chart.js data object, mutating existing datasets in place.
// Chart.js keys its animation state on the dataset objects, so replacing them would
// redraw from zero instead of animating to the new values.
func (d Data) apply(data jsi.Value) {
	data.Set("labels", d.Labels)
	sets := data.Get("datasets")
	for i, ds := range d.Datasets {
		if i < sets.Len() {
			ds.apply(sets.Index(i))
		} else {
			obj := jsi.ValueOf(jsi.Obj{})
			ds.apply(obj)
			sets.Call("push", obj)
		}
	}
	sets.Set("length", len(d.Datasets))
}

func (ds Dataset) apply(obj jsi.Value) {
	obj.Set("label", ds.Label)
	obj.Set("data", ds.Data)
	obj.Set("borderWidth", ds.BorderWidth)
	setOrDelete(obj, "backgroundColor", ds.BackgroundColor)
	setOrDelete(obj, "borderColor", ds.BorderColor)
}

func setOrDelete(obj jsi.Value, key string, colors []string) {
	if len(colors) == 0 {
		obj.Delete(key) // fall back to the default palette
		return
	}
	obj.Set(key, colors)
}

func (d Data) point(datasetIndex, index int) Point {
	pt := Point{DatasetIndex: datasetIndex, Index: index}
	if index < len(d.Labels) {
		pt.Label = d.Labels[index]
	}
	if datasetIndex < len(d.Datasets) && index < len(d.Datasets[datasetIndex].Data) {
		pt.Value = d.Datasets[datasetIndex].Data[index]
	}
	return pt
}

// child returns obj[key], creating an empty object there if it is missing. Only own
// properties count, so a key like "constructor" never resolves to an inherited value.
func child(obj jsi.Value, key string) jsi.Value {
	var v jsi.Value
	if jsi.Global().Get("Object").Call("hasOwn", obj, key).Bool() {
		v = obj.Get(key)
	}
	if v.Type() != "object" || v.IsNull() {
		v = jsi.ValueOf(jsi.Obj{})
		obj.Set(key, v)
	}
	return v
}
