//go:build js && wasm

package app

import (
	"fmt"
	"sync"
	"syscall/js"

	"goui/ui"
	"goui/wire"
)

type clientRoute struct {
	pattern string
	title   string
	render  func(props wire.RawMessage) (ui.Node, error)
}

// Client manages SSR hydration and client-side routing inside the browser WASM runtime.
type Client struct {
	layout LayoutFunc
	routes []clientRoute

	mu      sync.Mutex
	rt      *ui.Runtime
	current PageData
	loading bool
}

// NewClient creates a browser Client with the shared Layout component.
func NewClient(layout LayoutFunc) *Client {
	return &Client{layout: layout}
}

// Register adds a shared RouteSpec to the client-side router.
func (c *Client) Register[P any](route RouteSpec[P]) {
	c.routes = append(c.routes, clientRoute{
		pattern: route.Pattern,
		title:   route.Title,
		render: func(raw wire.RawMessage) (ui.Node, error) {
			var props P
			if len(raw) > 0 {
				if err := wire.Unmarshal(raw, &props); err != nil {
					return ui.Empty(), fmt.Errorf("decode route props for %s: %w", route.Pattern, err)
				}
			}
			return ui.C(route.View, props), nil
		},
	})
}

// Hydrate reads the server-embedded __GOUI_DATA__ payload, hydrates the SSR DOM inside
// selector, hooks browser navigation events, and keeps the WASM runtime alive.
func (c *Client) Hydrate(selector string) {
	doc := js.Global().Get("document")
	dataEl := doc.Call("getElementById", "__GOUI_DATA__")
	if !dataEl.IsNull() && !dataEl.IsUndefined() {
		raw := dataEl.Get("textContent").String()
		if err := wire.Unmarshal([]byte(raw), &c.current); err != nil {
			consoleError("goui: failed to parse __GOUI_DATA__: " + err.Error())
		}
	}
	if c.current.Path == "" {
		c.current.Path = cleanPath(js.Global().Get("location").Get("pathname").String())
	}

	root := c.buildTree()
	rt, err := ui.HydrateBrowser(selector, root)
	if err != nil {
		consoleError("goui: hydrate failed: " + err.Error())
		return
	}
	c.rt = rt

	popCb := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		path := cleanPath(js.Global().Get("location").Get("pathname").String())
		c.navigate(path, false)
		return nil
	})
	js.Global().Get("window").Call("addEventListener", "popstate", popCb)

	// Keep the Go WASM runtime running to service DOM events and goroutines.
	select {}
}

func (c *Client) buildTree() ui.Node {
	var pageNode ui.Node
	for _, r := range c.routes {
		if _, ok := MatchPattern(r.pattern, c.current.Path); ok {
			node, err := r.render(c.current.Props)
			if err != nil {
				pageNode = ui.Div(ui.Class("error"), ui.Text(err.Error()))
			} else {
				pageNode = node
			}
			break
		}
	}
	if pageNode.Kind() == ui.KindEmpty {
		pageNode = ui.Div(ui.H1(ui.Text("404")), ui.P(ui.Text("Page not found: "+c.current.Path)))
	}

	keyedPage := ui.Keyed(c.current.Path, pageNode)
	rootContent := keyedPage
	if c.layout != nil {
		rootContent = ui.C(c.layout, keyedPage)
	}
	return RouterContext.Provide(RouterState{
		Path:    c.current.Path,
		Params:  c.current.Params,
		Loading: c.loading,
		Navigate: func(path string) {
			c.navigate(path, true)
		},
	}, rootContent)
}

func (c *Client) navigate(path string, pushState bool) {
	target := cleanPath(path)
	c.mu.Lock()
	if target == c.current.Path && !c.loading {
		c.mu.Unlock()
		return
	}
	c.loading = true
	c.mu.Unlock()

	if c.rt != nil {
		c.rt.Update(c.buildTree())
	}

	go func() {
		encoded := js.Global().Call("encodeURIComponent", target).String()
		dataURL := "/_goui/data?path=" + encoded
		raw, err := fetchText(dataURL)
		if err != nil {
			consoleError("goui: navigation failed: " + err.Error())
			c.mu.Lock()
			c.loading = false
			c.mu.Unlock()
			if c.rt != nil {
				c.rt.Update(c.buildTree())
			}
			return
		}

		var next PageData
		if err := wire.Unmarshal(raw, &next); err != nil {
			consoleError("goui: decode route data failed: " + err.Error())
			c.mu.Lock()
			c.loading = false
			c.mu.Unlock()
			return
		}

		c.mu.Lock()
		c.current = next
		c.loading = false
		c.mu.Unlock()

		if pushState {
			js.Global().Get("history").Call("pushState", js.Null(), "", next.Path)
		}
		if next.Title != "" {
			js.Global().Get("document").Set("title", next.Title)
		}
		if c.rt != nil {
			c.rt.Update(c.buildTree())
		}
	}()
}

func fetchText(urlStr string) ([]byte, error) {
	type res struct {
		body []byte
		err  error
	}
	ch := make(chan res, 1)
	var onResp, onRespErr, onText, onTextErr js.Func
	var textBound bool
	release := func() {
		onResp.Release()
		onRespErr.Release()
		if textBound {
			onText.Release()
			onTextErr.Release()
		}
	}

	onResp = js.FuncOf(func(_ js.Value, args []js.Value) any {
		resp := args[0]
		if !resp.Get("ok").Bool() {
			ch <- res{err: fmt.Errorf("HTTP %d", resp.Get("status").Int())}
			return nil
		}
		onText = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			ch <- res{body: []byte(tArgs[0].String())}
			return nil
		})
		onTextErr = js.FuncOf(func(_ js.Value, eArgs []js.Value) any {
			ch <- res{err: fmt.Errorf("read response failed")}
			return nil
		})
		textBound = true
		resp.Call("text").Call("then", onText, onTextErr)
		return nil
	})
	onRespErr = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		ch <- res{err: fmt.Errorf("network error")}
		return nil
	})

	js.Global().Call("fetch", urlStr).Call("then", onResp, onRespErr)
	r := <-ch
	release()
	return r.body, r.err
}

func consoleError(msg string) {
	js.Global().Get("console").Call("error", msg)
}
