package shared

import (
	"fmt"

	"github.com/pavelgj/pogo/ui"
)

// BoundaryPage keeps its toggle outside the ErrorBoundary: flipping it re-renders the
// boundary, which retries its children, so the page recovers without a reload.
func BoundaryPage(c *ui.Ctx, _ struct{}) ui.Node {
	crash, setCrash := c.UseState(false)
	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Error boundary")),
		ui.Button(ui.Data("testid", "toggle-crash"), ui.OnClick(func() { setCrash(!crash) }), ui.Text("Toggle crash")),
		ui.ErrorBoundary(
			func(err any) ui.Node {
				return ui.P(ui.Data("testid", "eb-fallback"), ui.Textf("Widget failed: %v", err))
			},
			ui.C(Crashy, crash),
		),
	)
}

// Crashy panics while crash is set.
func Crashy(c *ui.Ctx, crash bool) ui.Node {
	if crash {
		panic(fmt.Errorf("crashy widget exploded"))
	}
	return ui.P(ui.Data("testid", "crashy-ok"), ui.Text("Widget healthy"))
}

// ItemPage shows the decoded :id param.
func ItemPage(c *ui.Ctx, props ItemProps) ui.Node {
	return ui.Section(ui.H1(ui.Text("Item")), ui.P(ui.Data("testid", "item-id"), ui.Text(props.ID)))
}

// BoomPage never renders: its loader always fails, so the ErrorView shows instead.
func BoomPage(c *ui.Ctx, _ struct{}) ui.Node {
	return ui.P(ui.Text("unreachable"))
}
