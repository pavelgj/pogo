package uitest_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

type benchItem struct {
	ID    string
	Title string
	Done  bool
}

func makeItems(n int) []benchItem {
	items := make([]benchItem, n)
	for i := range n {
		items[i] = benchItem{
			ID:    fmt.Sprintf("item-%d", i),
			Title: fmt.Sprintf("Task number %d", i),
			Done:  i%3 == 0,
		}
	}
	return items
}

func renderItemList(items []benchItem) ui.Node {
	return ui.Ul(ui.Class("todo-list"),
		ui.Map(items, func(it benchItem, _ int) ui.Node {
			return ui.Li(ui.Key(it.ID), ui.Class("todo-item"),
				ui.Label(ui.Class("todo-label"),
					ui.Input(ui.Type("checkbox"), ui.Checked(it.Done)),
					ui.Span(ui.IfItem(it.Done, ui.Class("done")), ui.Text(it.Title)),
				),
				ui.Button(ui.Class("btn"), ui.Text("Delete")),
			)
		}),
	)
}

func BenchmarkSSR_10Items(b *testing.B)   { benchSSR(b, 10) }
func BenchmarkSSR_100Items(b *testing.B)  { benchSSR(b, 100) }
func BenchmarkSSR_1000Items(b *testing.B) { benchSSR(b, 1000) }

func benchSSR(b *testing.B, n int) {
	items := makeItems(n)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_ = ui.RenderToString(renderItemList(items))
	}
}

func BenchmarkMount_100Items(b *testing.B) {
	items := makeItems(100)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s := uitest.Mount(renderItemList(items))
		s.Unmount()
	}
}

func BenchmarkHydrate_100Items(b *testing.B) {
	items := makeItems(100)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		s := uitest.Hydrate(renderItemList(items))
		s.Unmount()
	}
}

func BenchmarkKeyedUpdateSingle_100Items(b *testing.B) {
	itemsA := makeItems(100)
	itemsB := slices.Clone(itemsA)
	itemsB[50].Done = !itemsB[50].Done
	itemsB[50].Title = "Updated middle item"

	s := uitest.Mount(renderItemList(itemsA))
	defer s.Unmount()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i%2 == 0 {
			s.Update(renderItemList(itemsB))
		} else {
			s.Update(renderItemList(itemsA))
		}
	}
}

func BenchmarkKeyedReverse_100Items(b *testing.B) {
	itemsA := makeItems(100)
	itemsB := slices.Clone(itemsA)
	slices.Reverse(itemsB)

	s := uitest.Mount(renderItemList(itemsA))
	defer s.Unmount()

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if i%2 == 0 {
			s.Update(renderItemList(itemsB))
		} else {
			s.Update(renderItemList(itemsA))
		}
	}
}

func BenchmarkCounterClick(b *testing.B) {
	counter := func(c *ui.Ctx) ui.Node {
		n, setN := c.UseState(0)
		return ui.Div(
			ui.H2(ui.Textf("Count: %d", n)),
			ui.Button(
				ui.Data("testid", "inc"),
				ui.OnClick(func() { setN(n + 1) }),
				ui.Text("+1"),
			),
		)
	}
	s := uitest.Mount(ui.C0(counter))
	defer s.Unmount()
	btn := s.ByTestID("inc")

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		btn.Click()
	}
}
