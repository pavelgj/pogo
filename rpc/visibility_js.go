//go:build js && wasm

package rpc

import (
	"syscall/js"

	"github.com/pavelgj/pogo/ui"
)

// usePageVisible tracks document.visibilityState so polling can pause in
// background tabs.
func usePageVisible(c *ui.Ctx) bool {
	doc := js.Global().Get("document")
	hidden := func() bool { return doc.Truthy() && doc.Get("hidden").Truthy() }
	visible, setVisible := c.UseState(!hidden())
	c.UseEffect(func() func() {
		if !doc.Truthy() {
			return nil
		}
		cb := js.FuncOf(func(js.Value, []js.Value) any {
			setVisible(!hidden())
			return nil
		})
		doc.Call("addEventListener", "visibilitychange", cb)
		return func() {
			doc.Call("removeEventListener", "visibilitychange", cb)
			cb.Release()
		}
	})
	return visible
}
