//go:build js && wasm

package app

import (
	"fmt"
	"strings"
	"sync"
	"syscall/js"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

type clientRoute struct {
	pattern string
	title   string
	render  func(props wire.RawMessage) (ui.Node, error)
}

type navMode uint8

const (
	navPush navMode = iota
	navReplace
	navPop
	navReload
)

// Client manages SSR hydration and client-side routing inside the browser WASM runtime.
type Client struct {
	layout       LayoutFunc
	routes       []clientRoute
	appData      []clientAppData
	notFoundView func(c *ui.Ctx, path string) ui.Node
	errorView    func(c *ui.Ctx, status int, msg string) ui.Node

	mu        sync.Mutex
	rt        *ui.Runtime
	current   PageData
	loading   bool
	navErr    int
	navErrMsg string
}

// NewClient creates a browser Client with the shared Layout component.
func NewClient(layout LayoutFunc) *Client {
	return &Client{layout: layout}
}

// SetNotFoundView configures a custom 404 component rendered during client navigation.
func (c *Client) SetNotFoundView(fn func(c *ui.Ctx, path string) ui.Node) {
	c.notFoundView = fn
}

// SetErrorView configures a custom error component rendered when a route loader fails.
func (c *Client) SetErrorView(fn func(c *ui.Ctx, status int, msg string) ui.Node) {
	c.errorView = fn
}

type clientAppData struct {
	name string
	wrap func(raw wire.RawMessage, child ui.Node) ui.Node
}

// RegisterAppData registers a shared AppDataSpec so global server data (such as the
// signed-in user) is decoded on hydration and every navigation and provided via app.UseAppData.
// Register every spec the server handles; unregistered ones are ignored on the client.
func (c *Client) RegisterAppData[T any](spec AppDataSpec[T]) {
	for _, d := range c.appData {
		if d.name == spec.name {
			panic("pogo: RegisterAppData called twice for app data " + spec.name)
		}
	}
	c.appData = append(c.appData, clientAppData{name: spec.name, wrap: func(raw wire.RawMessage, child ui.Node) ui.Node {
		var val T
		if len(raw) > 0 {
			if err := wire.Unmarshal(raw, &val); err != nil {
				consoleError("pogo: decode appData " + spec.name + " failed: " + err.Error())
			}
		}
		return spec.Provide(val, child)
	}})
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

// Hydrate reads the server-embedded __POGO_DATA__ payload, hydrates the SSR DOM inside
// selector, hooks browser navigation events, and keeps the WASM runtime alive.
func (c *Client) Hydrate(selector string) {
	doc := js.Global().Get("document")
	dataEl := doc.Call("getElementById", "__POGO_DATA__")
	if !dataEl.IsNull() && !dataEl.IsUndefined() {
		raw := dataEl.Get("textContent").String()
		if err := wire.Unmarshal([]byte(raw), &c.current); err != nil {
			consoleError("pogo: failed to parse __POGO_DATA__: " + err.Error())
		}
	}
	if c.current.Path == "" {
		loc := js.Global().Get("location")
		c.current.Path = cleanPath(loc.Get("pathname").String())
		c.current.RawQuery = strings.TrimPrefix(loc.Get("search").String(), "?")
	}

	root := c.buildTree()
	rt, err := ui.HydrateBrowser(selector, root)
	if err != nil {
		consoleError("pogo: hydrate failed: " + err.Error())
		return
	}
	c.rt = rt

	popCb := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		loc := js.Global().Get("location")
		full := loc.Get("pathname").String() + loc.Get("search").String()
		c.navigate(full, navPop)
		return nil
	})
	js.Global().Get("window").Call("addEventListener", "popstate", popCb)

	select {}
}

func (c *Client) buildTree() ui.Node {
	var pageNode ui.Node
	if c.navErr != 0 {
		if c.navErr == 404 && c.notFoundView != nil {
			pageNode = ui.C(c.notFoundView, c.current.Path)
		} else if c.errorView != nil {
			status, msg := c.navErr, c.navErrMsg
			pageNode = ui.C(func(ctx *ui.Ctx, _ struct{}) ui.Node {
				return c.errorView(ctx, status, msg)
			}, struct{}{})
		} else {
			pageNode = ui.Div(ui.Class("stack"), ui.H1(ui.Textf("%d", c.navErr)), ui.P(ui.Text(c.navErrMsg)))
		}
	} else {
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
			if c.notFoundView != nil {
				pageNode = ui.C(c.notFoundView, c.current.Path)
			} else {
				pageNode = ui.Div(ui.H1(ui.Text("404")), ui.P(ui.Text("Page not found: "+c.current.Path)))
			}
		}
	}

	keyedPage := ui.Keyed(c.current.Path, pageNode)
	rootContent := keyedPage
	if c.layout != nil {
		rootContent = ui.C(c.layout, keyedPage)
	}
	for i := len(c.appData) - 1; i >= 0; i-- {
		d := c.appData[i]
		rootContent = d.wrap(c.current.AppData[d.name], rootContent)
	}
	return RouterContext.Provide(RouterState{
		Path:     c.current.Path,
		RawQuery: c.current.RawQuery,
		Query:    ParseQuery(c.current.RawQuery),
		Params:   c.current.Params,
		Loading:  c.loading,
		Navigate: func(u string) {
			c.navigate(u, navPush)
		},
		Replace: func(u string) {
			c.navigate(u, navReplace)
		},
		Reload: func() {
			c.mu.Lock()
			full := formatFullURL(c.current.Path, c.current.RawQuery)
			c.mu.Unlock()
			c.navigate(full, navReload)
		},
	}, rootContent)
}

func formatFullURL(path, rawQuery string) string {
	if rawQuery == "" {
		return path
	}
	return path + "?" + rawQuery
}

func (c *Client) navigate(rawURL string, mode navMode) {
	if !isInternalHref(rawURL) {
		js.Global().Get("location").Call("assign", rawURL)
		return
	}
	targetPath, rawQuery := SplitURL(rawURL)
	fullTarget := formatFullURL(targetPath, rawQuery)

	c.mu.Lock()
	curFull := formatFullURL(c.current.Path, c.current.RawQuery)
	if mode != navReload && fullTarget == curFull && !c.loading {
		c.mu.Unlock()
		return
	}
	c.loading = true
	c.mu.Unlock()

	if c.rt != nil {
		c.rt.Update(c.buildTree())
	}

	go func() {
		encoded := js.Global().Call("encodeURIComponent", fullTarget).String()
		dataURL := "/_pogo/data?path=" + encoded
		status, raw, err := fetchText(dataURL)
		var failed PageData
		if err == nil && (status < 200 || status >= 300) {
			// pogo answers failed loads with a JSON PageData carrying Status/Error and fresh
			// AppData; anything else (proxy pages, plain text) falls back to the raw body.
			if wire.Unmarshal(raw, &failed) != nil || failed.Status == 0 {
				msg := strings.TrimSpace(string(raw))
				if msg == "" {
					msg = fmt.Sprintf("HTTP %d", status)
				}
				failed = PageData{Status: status, Error: msg}
			}
			err = fmt.Errorf("%s", failed.Error)
		}
		if err != nil {
			consoleError("pogo: navigation failed: " + err.Error())
			c.mu.Lock()
			c.loading = false
			c.navErr = failed.Status
			if c.navErr == 0 {
				c.navErr = status
			}
			if c.navErr == 0 {
				c.navErr = 500
			}
			c.navErrMsg = err.Error()
			c.current.Path = targetPath
			c.current.RawQuery = rawQuery
			c.current.Params = nil
			c.current.Props = nil
			if failed.AppData != nil {
				c.current.AppData = failed.AppData
			}
			errStatus := c.navErr
			c.mu.Unlock()
			// Keep the address bar in sync with the error view, so reload and back/forward
			// behave like a full page load of the failing URL would.
			c.updateHistory(mode, fullTarget)
			applyHead(PageData{Head: Head{Title: errorTitle(errStatus)}})
			if c.rt != nil {
				c.rt.Update(c.buildTree())
			}
			return
		}

		var next PageData
		if err := wire.Unmarshal(raw, &next); err != nil {
			consoleError("pogo: decode route data failed: " + err.Error())
			c.mu.Lock()
			c.loading = false
			c.mu.Unlock()
			return
		}

		if next.Redirect != "" {
			c.mu.Lock()
			c.loading = false
			c.mu.Unlock()
			c.navigate(next.Redirect, navReplace)
			return
		}

		c.mu.Lock()
		c.current = next
		c.loading = false
		c.navErr = 0
		c.navErrMsg = ""
		c.mu.Unlock()

		c.updateHistory(mode, formatFullURL(next.Path, next.RawQuery))
		applyHead(next)
		if c.rt != nil {
			c.rt.Update(c.buildTree())
		}
	}()
}

// updateHistory records url in the session history. Pop and reload navigations already
// sit on the right entry, so they leave history alone.
func (c *Client) updateHistory(mode navMode, url string) {
	switch mode {
	case navPush:
		js.Global().Get("history").Call("pushState", js.Null(), "", url)
	case navReplace:
		js.Global().Get("history").Call("replaceState", js.Null(), "", url)
	}
}

func errorTitle(status int) string {
	switch status {
	case 404:
		return "404 - Not Found"
	case 500:
		return "500 - Internal Server Error"
	}
	return fmt.Sprintf("%d - Error", status)
}

// applyHead syncs <title> and the pogo-managed <meta> tags with pd. Managed tags from the
// previous page are removed first, so tags never leak across navigations.
func applyHead(pd PageData) {
	doc := js.Global().Get("document")
	title := pd.Head.Title
	if title == "" {
		title = pd.Title
	}
	if title != "" {
		doc.Set("title", title)
	}
	head := doc.Get("head")
	stale := doc.Call("querySelectorAll", "meta["+headMetaAttr+"]")
	for i := stale.Length() - 1; i >= 0; i-- {
		stale.Index(i).Call("remove")
	}
	for _, t := range pd.Head.metaTags() {
		meta := doc.Call("createElement", "meta")
		meta.Call("setAttribute", t.Attr, t.Key)
		meta.Call("setAttribute", "content", t.Content)
		meta.Call("setAttribute", headMetaAttr, "")
		head.Call("appendChild", meta)
	}
}

func fetchText(urlStr string) (int, []byte, error) {
	type res struct {
		status int
		body   []byte
		err    error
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
		status := resp.Get("status").Int()

		onText = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			ch <- res{status: status, body: []byte(tArgs[0].String())}
			return nil
		})
		onTextErr = js.FuncOf(func(_ js.Value, _ []js.Value) any {
			ch <- res{status: status, err: fmt.Errorf("read response failed")}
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

	opts := js.Global().Get("Object").New()
	opts.Set("credentials", "same-origin")
	if extra := rpc.ExtraHeaders(); len(extra) > 0 {
		headers := js.Global().Get("Object").New()
		for k, v := range extra {
			headers.Set(k, v)
		}
		opts.Set("headers", headers)
	}

	js.Global().Call("fetch", urlStr, opts).Call("then", onResp, onRespErr)
	r := <-ch
	release()
	return r.status, r.body, r.err
}

func consoleError(msg string) {
	js.Global().Get("console").Call("error", msg)
}
