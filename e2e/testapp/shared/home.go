package shared

import (
	"fmt"
	"slices"
	"time"

	"github.com/pavelgj/pogo/ui"
)

// HomePage covers the core component model: state, memo, mount effects, controlled
// inputs, keyed lists and SSR escaping of loader data.
func HomePage(c *ui.Ctx, props HomeProps) ui.Node {
	count, setCount := c.UseState(0)
	note, setNote := c.UseState("")
	items, updateItems := c.UseStateFunc(props.Items)
	mountRuns, setMountRuns := c.UseState(0)
	renders := c.UseRef(0)

	doubled := c.UseMemo(func() int { return count * 2 }, count)

	// Runs once after hydration; a regression that remounts the page shows up as >1.
	c.UseEffect(func() func() {
		setMountRuns(mountRuns + 1)
		return nil
	})

	renders.Current++ // dev_test.go inserts code after this line

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Data("testid", "greeting"), ui.Text("Hello, "+props.Greeting)),
		ui.P(ui.Data("testid", "breaker"), ui.Text(props.ScriptBreaker)),
		ui.P(ui.Text("Rendered at "), ui.C(LocalTime, props.RenderedAtMs)),
		ui.Div(ui.Class("card"),
			ui.P(ui.Data("testid", "count"), ui.Textf("Count: %d (doubled: %d)", count, doubled)),
			ui.Button(ui.Data("testid", "inc"), ui.OnClick(func() { setCount(count + 1) }), ui.Text("+1")),
			ui.P(ui.Data("testid", "effect-runs"), ui.Textf("Mount effects: %d", mountRuns)),
		),
		ui.Div(ui.Class("card"),
			ui.Label(ui.Text("Note "),
				ui.Input(ui.Data("testid", "note"), ui.Type("text"), ui.Value(note), ui.OnInput(setNote)),
			),
			ui.P(ui.Data("testid", "note-echo"), ui.Textf("Note: %q", note)),
		),
		ui.Div(ui.Class("card"),
			ui.Ul(ui.Data("testid", "items"),
				ui.Map(items, func(it Item, _ int) ui.Node {
					return ui.Li(ui.Key(it.ID), ui.Data("testid", "item-"+it.ID), ui.Text(it.Name))
				}),
			),
			ui.Button(ui.Data("testid", "reverse"), ui.OnClick(func() {
				updateItems(func(prev []Item) []Item {
					next := slices.Clone(prev)
					slices.Reverse(next)
					return next
				})
			}), ui.Text("Reverse")),
			ui.Button(ui.Data("testid", "add-item"), ui.OnClick(func() {
				updateItems(func(prev []Item) []Item {
					id := fmt.Sprintf("n%d", len(prev)+1)
					return append(slices.Clone(prev), Item{ID: id, Name: "Item " + id})
				})
			}), ui.Text("Add item")),
		),
	)
}

// LocalTime shows a server timestamp in the browser's time zone. SSR runs in the
// server's zone, so it renders a placeholder rather than a wrong time; the
// hydration render matches it and the follow-up render fills in the local time.
func LocalTime(c *ui.Ctx, ms int64) ui.Node {
	t := time.UnixMilli(ms)
	label := "--:--"
	if c.UseHydrated() {
		label = t.Format("15:04") // time.Local is the browser's zone
	}
	return ui.Time(ui.Data("testid", "local-time"), ui.Attr("datetime", t.UTC().Format(time.RFC3339)), ui.Text(label))
}
