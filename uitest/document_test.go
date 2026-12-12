package uitest_test

import (
	"fmt"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestUseHotkeyAndDocumentEvent(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		opened, setOpened := c.UseState(0)
		slashes, setSlashes := c.UseState(0)
		clicks, setClicks := c.UseState(0)
		c.UseHotkey("mod+k", func() { setOpened(opened + 1) })
		c.UseHotkey("/", func() { setSlashes(slashes + 1) })
		c.UseDocumentEvent("click", func(ui.Event) { setClicks(clicks + 1) })
		return ui.Span(ui.Data("testid", "out"), ui.Textf("%d %d %d", opened, slashes, clicks))
	}
	s := uitest.Mount(ui.C0(comp))
	out := s.ByTestID("out")

	s.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true})
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "k", MetaKey: true}) // not mod off Apple
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "/"})
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "/", TargetEditable: true}) // typing
	s.DispatchDocument(ui.Event{Type: "click"})
	s.DispatchDocument(ui.Event{Type: "click"})
	if got := out.Text(); got != "1 1 2" {
		t.Fatalf("counts = %q, want \"1 1 2\"", got)
	}

	s.Unmount()
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true}) // listeners removed; must not panic
}

func TestUseHotkeyAppleKeyboard(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		n, setN := c.UseState(0)
		c.UseHotkey("mod+k", func() { setN(n + 1) })
		return ui.Span(ui.Data("testid", "n"), ui.Textf("%d", n))
	}
	s := uitest.Mount(ui.C0(comp), uitest.WithAppleKeyboard())
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true})
	s.DispatchDocument(ui.Event{Type: "keydown", Key: "k", MetaKey: true})
	if got := s.ByTestID("n").Text(); got != "1" {
		t.Fatalf("n = %s, want 1 (only Cmd+K)", got)
	}
}

func TestDialogShowModalAndClose(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		open, setOpen := c.UseState(false)
		closes, setCloses := c.UseStateFunc(0)
		dlg := c.UseDOMRef()
		c.UseEffect(func() func() {
			if open {
				dlg.ShowModal()
			} else {
				dlg.Close()
			}
			return nil
		}, open)
		return ui.Div(
			ui.Button(ui.Data("testid", "open"), ui.OnClick(func() { setOpen(true) })),
			ui.Dialog(ui.Data("testid", "dlg"), ui.AttachRef(dlg),
				ui.On("close", func(ui.Event) {
					setCloses(func(n int) int { return n + 1 })
					setOpen(false)
				}),
				ui.Button(ui.Data("testid", "done"), ui.OnClick(func() { setOpen(false) })),
			),
			ui.Span(ui.Data("testid", "closes"), ui.Textf("%d", closes)),
		)
	}
	s := uitest.Mount(ui.C0(comp))
	dlg := s.ByTestID("dlg")
	if dlg.HasAttr("open") {
		t.Fatal("dialog open on mount")
	}
	s.ByTestID("open").Click()
	if !dlg.HasAttr("open") {
		t.Fatal("ShowModal should set open")
	}
	s.ByTestID("done").Click()
	if dlg.HasAttr("open") {
		t.Fatal("Close should clear open")
	}
	if got := s.ByTestID("closes").Text(); got != "1" {
		t.Fatalf("close events = %s, want 1", got)
	}
}

func TestDOMRefLayoutStickToBottom(t *testing.T) {
	comp := func(c *ui.Ctx) ui.Node {
		lines, setLines := c.UseState([]string{"a"})
		box := c.UseDOMRef()
		stuck := c.UseRef(true)
		c.UseEffect(func() func() {
			if stuck.Current {
				box.SetScrollTop(box.ScrollHeight())
			}
			return nil
		}, len(lines))
		items := make([]ui.Item, 0, len(lines)+3)
		items = append(items, ui.Data("testid", "log"), ui.AttachRef(box),
			ui.On("scroll", func(ui.Event) {
				stuck.Current = box.ScrollTop()+box.ClientHeight() >= box.ScrollHeight()-1
			}))
		for _, l := range lines {
			items = append(items, ui.P(ui.Text(l)))
		}
		return ui.Div(
			ui.Div(items...),
			ui.Button(ui.Data("testid", "add"), ui.OnClick(func() {
				setLines(append(lines, fmt.Sprint(len(lines))))
			})),
			ui.Span(ui.Data("testid", "w"), ui.Textf("%.0f", box.ClientWidth())),
		)
	}
	s := uitest.Mount(ui.C0(comp))
	log := s.ByTestID("log")
	log.SetLayout(uitest.Layout{ScrollHeight: 500, ClientHeight: 100, ClientWidth: 320})

	s.ByTestID("add").Click()
	if got := log.ScrollTop(); got != 400 {
		t.Fatalf("scrollTop = %v, want 400 (clamped to bottom)", got)
	}
	log.Scroll(50) // user scrolls up: stop following
	log.SetLayout(uitest.Layout{ScrollHeight: 600, ClientHeight: 100, ClientWidth: 320})
	s.ByTestID("add").Click()
	if got := log.ScrollTop(); got != 50 {
		t.Fatalf("scrollTop = %v, want 50 (not stuck)", got)
	}
	if got := s.ByTestID("w").Text(); got != "320" {
		t.Fatalf("ClientWidth during render = %s, want 320", got)
	}
}
