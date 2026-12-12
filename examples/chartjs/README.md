# pogo + Chart.js

Wraps [Chart.js](https://www.chartjs.org), loaded from its CDN, in a typed Go component with [`pogo/jsi`](../../jsi). The page is the Chart.js getting-started bar chart, driven by Go state: click a bar to vote for it, switch chart types, and hover for a tooltip whose text is computed in Go.

```sh
cd examples/chartjs
pogo dev
```

Chart.js comes from jsDelivr, so the browser needs network access. For offline or embedded builds, download the bundle into `public/vendor/` and point `chart.Src` at `/public/vendor/chart.umd.min.js`.

## Using the wrapper

[`chart`](chart/chart.go) is a regular pogo component. The config is typed except `Options`, which goes to Chart.js as-is:

```go
ui.C(chart.Chart, chart.Props{
	Type: chart.Bar,
	Data: chart.Data{
		Labels: []string{"Red", "Blue", "Yellow", "Green", "Purple", "Orange"},
		Datasets: []chart.Dataset{{
			Label:       "# of Votes",
			Data:        votes, // Go state; changes animate in the live chart
			BorderWidth: 1,
		}},
	},
	Options: jsi.Obj{"scales": jsi.Obj{"y": jsi.Obj{"beginAtZero": true}}},
	OnClick: func(pt chart.Point) { vote(pt.Index) },
	TooltipLabel: func(pt chart.Point) string {
		return fmt.Sprintf("%g votes", pt.Value)
	},
})
```

Changing `Data` updates the existing chart (`chart.update()`), while changing `Type` or `Options` re-creates it.

## How it works

The wrapper follows the general recipe for third-party widgets:

1. `jsi.UseScript(c, chart.Src, jsi.ScriptOptions{Integrity: chart.Integrity})` adds one `<script>` tag per page and re-renders when it loads. The pinned SRI hash makes the browser refuse a tampered CDN copy. During SSR and in native tests it reports not loaded, so the server renders a sized placeholder.
2. The component renders an empty `<canvas>` and hands it to `new Chart(...)` in an effect gated on `ready`, via `jsi.Node(ref)`. Chart.js owns the canvas, and the reconciler leaves the attributes Chart.js sets alone.
3. Go config is converted to plain JS values (`jsi.Obj`, slices, primitives); structs are not converted implicitly.
4. `jsi.UseFunc` turns `OnClick` and `TooltipLabel` into stable JS functions that always run the latest props. The tooltip callback returns a Go string to Chart.js.
5. A second effect keyed on `Data` mutates the live chart's datasets and calls `update()`, so Chart.js animates between values.

[`shared/votes_test.go`](shared/votes_test.go) tests the page natively with `uitest`; the jsi hooks stay inert there, so no browser is needed.
