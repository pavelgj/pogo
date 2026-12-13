//go:build js && wasm

package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall/js"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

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
	routes       []routeEntry
	appData      []clientAppData
	notFoundView func(c *ui.Ctx, path string) ui.Node
	errorView    func(c *ui.Ctx, status int, msg string) ui.Node

	mu        sync.Mutex
	rt        *ui.Runtime
	current   PageData
	loading   bool
	navErr    int
	navErrMsg string
	// navSeq numbers navigations; only the latest may commit, so a slow /a can't
	// land after a newer /b. navAbort cancels the latest one's data fetch.
	navSeq   uint64
	navAbort context.CancelFunc

	// head applies UseTitle/UseRootAttr/... to the live document; origAttrs holds
	// each managed attribute's value from before the first write (nil if absent).
	head      *headManager
	origAttrs map[headKey]*string
	// appDataGen counts UseSetAppData calls; appDataSetAt records the count at the
	// last set per spec, so navigations that started earlier keep the client value.
	appDataGen   uint64
	appDataSetAt map[string]uint64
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

// Register adds shared routes to the client-side router. Prefer passing the app's whole
// route list (client.Register(shared.Routes...)) so it can't drift from the server.
func (c *Client) Register(routes ...Route) {
	for _, r := range routes {
		e := r.entry()
		if c.hasPattern(e.pattern) {
			panic("pogo: client.Register called twice for " + e.pattern)
		}
		c.routes = append(c.routes, e)
	}
}

func (c *Client) hasPattern(pattern string) bool {
	p := cleanPath(pattern)
	for _, r := range c.routes {
		if cleanPath(r.pattern) == p {
			return true
		}
	}
	return false
}

func (c *Client) matchRoute(path string) *routeEntry {
	for i := range c.routes {
		if _, ok := MatchPattern(c.routes[i].pattern, path); ok {
			return &c.routes[i]
		}
	}
	return nil
}

// reportMissingRoutes flags routes the server handles but the client was never given. It
// logs to the console and, in dev mode, shows the error overlay.
func reportMissingRoutes(paths ...string) {
	msg := "pogo: the server handles " + strings.Join(paths, ", ") + " but no client route matches. Register routes on the client, ideally via a shared list: client.Register(shared.Routes...). Until then these pages fall back to full page loads."
	consoleError(msg)
	if fn := js.Global().Get("__pogoDevError"); fn.Type() == js.TypeFunction {
		fn.Invoke(msg)
	}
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
	// Dev mode: the server sends its route list so missing client routes show up on the
	// first page load, not only when someone navigates to them.
	var missing []string
	for _, p := range c.current.Routes {
		if !c.hasPattern(p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		reportMissingRoutes(missing...)
	}
	if c.current.Status != 0 {
		// SSR rendered an error page; hydrate the matching error view, not the route's page.
		c.navErr, c.navErrMsg = c.current.Status, c.current.Error
	} else if c.matchRoute(c.current.Path) == nil {
		// The server rendered a real page the client can't reproduce. Hydrating would
		// replace it with the client's 404 view, so leave the SSR HTML static instead;
		// links on it then work as plain full page loads.
		if len(c.current.Routes) == 0 {
			reportMissingRoutes(c.current.Path)
		}
		return
	}

	c.seedOrigAttrs(doc)
	c.head = &headManager{routeTitle: pageTitle(c.current), apply: c.applyHeadKey}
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
	rootContent = appDataSetterContext.Provide(c.setAppData, headContext.Provide(c.head, rootContent))
	return RouterContext.Provide(RouterState{
		Path:     c.current.Path,
		RawQuery: c.current.RawQuery,
		Query:    ParseQuery(c.current.RawQuery),
		Params:   c.current.Params,
		Loading:  c.loading,
		Navigate: func(u string, opts ...NavOption) {
			c.navigate(u, navPush, opts...)
		},
		Replace: func(u string, opts ...NavOption) {
			c.navigate(u, navReplace, opts...)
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

// setAppData backs app.UseSetAppData.
func (c *Client) setAppData(name string, raw wire.RawMessage) {
	c.mu.Lock()
	if c.current.AppData == nil {
		c.current.AppData = map[string]wire.RawMessage{}
	}
	c.current.AppData[name] = raw
	c.appDataGen++
	if c.appDataSetAt == nil {
		c.appDataSetAt = map[string]uint64{}
	}
	c.appDataSetAt[name] = c.appDataGen
	c.mu.Unlock()
	if c.rt != nil {
		c.rt.Update(c.buildTree())
	}
}

// keepClientAppData copies values set by UseSetAppData after generation gen into
// appData. A navigation that started before the set may have been loaded before
// the save it reflects, and would flip the value back. Call with c.mu held.
func (c *Client) keepClientAppData(gen uint64, appData map[string]wire.RawMessage) map[string]wire.RawMessage {
	for name, at := range c.appDataSetAt {
		if at <= gen {
			continue
		}
		if appData == nil {
			appData = map[string]wire.RawMessage{}
		}
		appData[name] = c.current.AppData[name]
	}
	return appData
}

func (c *Client) navigate(rawURL string, mode navMode, opts ...NavOption) {
	// Query-only URLs stay on the current path; "" is an empty Query.String().
	if rawURL == "" || strings.HasPrefix(rawURL, "?") {
		c.mu.Lock()
		rawURL = c.current.Path + rawURL
		c.mu.Unlock()
	}
	// Only same-origin paths: router.Navigate(userInput) must not become an open
	// redirect or run a "javascript:" URL. Links to other sites are plain <a>s.
	if !isLocalPath(rawURL) {
		consoleError("pogo: router navigation to " + strconv.Quote(rawURL) + " ignored: only same-origin paths like \"/todos\" are allowed (use an <a href> or window.location for external URLs)")
		return
	}
	targetPath, rawQuery := SplitURL(rawURL)
	fullTarget := formatFullURL(targetPath, rawQuery)

	c.mu.Lock()
	curFull := formatFullURL(c.current.Path, c.current.RawQuery)
	// After a failed load the URL already points at the target; clicking the same
	// link again should retry, not be swallowed as a no-op.
	if mode != navReload && fullTarget == curFull && !c.loading && c.navErr == 0 {
		c.mu.Unlock()
		return
	}
	if mode == navPush && fullTarget == curFull {
		// Retrying the current URL: don't stack a duplicate history entry.
		mode = navReplace
	}
	if collectNavOptions(opts).shallow && targetPath == c.current.Path && !c.loading && c.navErr == 0 {
		// Same page, new query: keep Props and Params, skip the loader.
		c.current.RawQuery = rawQuery
		c.mu.Unlock()
		c.updateHistory(mode, fullTarget)
		if c.rt != nil {
			c.rt.Update(c.buildTree())
		}
		return
	}
	// A newer navigation wins: abort the older fetch on the wire (its loader sees
	// r.Context() cancelled) and let seq checks drop anything already in flight.
	if c.navAbort != nil {
		c.navAbort()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.navSeq++
	seq := c.navSeq
	c.navAbort = cancel
	c.loading = true
	appDataGen := c.appDataGen
	c.mu.Unlock()

	if c.rt != nil {
		c.rt.Update(c.buildTree())
	}

	go func() {
		encoded := js.Global().Call("encodeURIComponent", fullTarget).String()
		dataURL := "/_pogo/data?path=" + encoded
		status, raw, redirected, err := fetchText(ctx, dataURL)
		if ctx.Err() != nil {
			return // superseded; the newer navigation owns loading and the view
		}
		var next, failed PageData
		// Middleware may answer a navigation fetch with something other than PageData
		// (a plain 403, a redirect to an HTML login page, a proxy error page). Load the
		// URL for real then, so the user sees exactly what a full page load shows.
		if err == nil && (redirected || !decodePageData(raw, status, &next, &failed)) {
			c.mu.Lock()
			latest := c.finishNav(seq)
			c.mu.Unlock()
			if latest {
				c.fullLoad(mode, fullTarget)
			}
			return
		}
		if err == nil && failed.Status != 0 {
			err = fmt.Errorf("%s", failed.Error)
		}
		if err != nil {
			c.mu.Lock()
			if !c.finishNav(seq) {
				c.mu.Unlock()
				return
			}
			consoleError("pogo: navigation failed: " + err.Error())
			c.navErr = failed.Status
			if c.navErr == 0 {
				c.navErr = 500
			}
			c.navErrMsg = err.Error()
			c.current.Path = targetPath
			c.current.RawQuery = rawQuery
			c.current.Params = nil
			c.current.Props = nil
			if failed.AppData != nil {
				c.current.AppData = c.keepClientAppData(appDataGen, failed.AppData)
			}
			errStatus := c.navErr
			c.mu.Unlock()
			// Keep the address bar in sync with the error view, so reload and back/forward
			// behave like a full page load of the failing URL would.
			c.updateHistory(mode, fullTarget)
			c.applyHead(PageData{Head: Head{Title: errorTitle(errStatus)}})
			if c.rt != nil {
				c.rt.Update(c.buildTree())
			}
			return
		}

		if next.Redirect != "" {
			c.mu.Lock()
			latest := c.finishNav(seq)
			c.mu.Unlock()
			if !latest {
				return
			}
			// The server only sends local paths or http(s) URLs (see app.Redirect);
			// re-check so nothing else ever reaches location.assign.
			switch {
			case isLocalPath(next.Redirect):
				// A push has not written to history yet, so keep navPush to preserve
				// the origin page. Other modes already sit on the entry being
				// redirected away from, so replace it.
				redirMode := navReplace
				if mode == navPush {
					redirMode = navPush
				}
				c.navigate(next.Redirect, redirMode)
			case isHTTPURL(next.Redirect):
				c.fullLoad(mode, next.Redirect)
			default:
				consoleError("pogo: ignored unsafe redirect to " + strconv.Quote(next.Redirect))
			}
			return
		}

		if c.matchRoute(next.Path) == nil {
			// The server served data for a page this client can't render; let the browser
			// load it for real.
			c.mu.Lock()
			latest := c.finishNav(seq)
			c.mu.Unlock()
			if latest {
				reportMissingRoutes(next.Path)
				c.fullLoad(mode, fullTarget)
			}
			return
		}

		c.mu.Lock()
		if !c.finishNav(seq) {
			c.mu.Unlock()
			return
		}
		next.AppData = c.keepClientAppData(appDataGen, next.AppData)
		c.current = next
		c.navErr = 0
		c.navErrMsg = ""
		c.mu.Unlock()

		c.updateHistory(mode, formatFullURL(next.Path, next.RawQuery))
		c.applyHead(next)
		if c.rt != nil {
			c.rt.Update(c.buildTree())
		}
	}()
}

// finishNav reports whether navigation seq is still the latest and, if so, ends
// it: clears loading and releases its context. Superseded navigations must not
// touch client state. Call with c.mu held.
func (c *Client) finishNav(seq uint64) bool {
	if seq != c.navSeq {
		return false
	}
	c.loading = false
	if c.navAbort != nil {
		c.navAbort()
		c.navAbort = nil
	}
	return true
}

// decodePageData sorts a /_pogo/data response: a 2xx PageData goes to next, a pogo
// error PageData (non-2xx with Status set) to failed. It returns false for anything
// else.
func decodePageData(raw []byte, status int, next, failed *PageData) bool {
	if status >= 200 && status < 300 {
		return wire.Unmarshal(raw, next) == nil
	}
	return wire.Unmarshal(raw, failed) == nil && failed.Status != 0
}

// fullLoad hands url to the browser. Push keeps history semantics; other modes
// already sit on the right entry, so they replace it.
func (c *Client) fullLoad(mode navMode, url string) {
	loc := js.Global().Get("location")
	if mode == navPush {
		loc.Call("assign", url)
	} else {
		loc.Call("replace", url)
	}
}

// updateHistory records url in the session history. Pop and reload navigations already
// sit on the right entry, so they leave history alone.
func (c *Client) updateHistory(mode navMode, url string) {
	// pushState throws (crashing the WASM instance) for cross-origin URLs; navigate
	// only produces local paths, so this is a backstop.
	if !isLocalPath(url) {
		consoleError("pogo: refusing to record non-local URL " + strconv.Quote(url) + " in history")
		return
	}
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

// pageTitle is the route title a payload asks for, before UseTitle and templates.
func pageTitle(pd PageData) string {
	if pd.Head.Title != "" {
		return pd.Head.Title
	}
	return pd.Title
}

// applyHead syncs <title> and the pogo-managed <meta> tags with pd. Managed tags from the
// previous page are removed first, so tags never leak across navigations.
func (c *Client) applyHead(pd PageData) {
	doc := js.Global().Get("document")
	// An empty route title keeps the previous one, as a full load without <title> would.
	if title := pageTitle(pd); title != "" {
		c.head.setRouteTitle(title)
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

// seedOrigAttrs loads the Document's own <html>/<body> attribute values that
// SSR overrode (headBaseAttr), so unmounting the setter restores those rather
// than the override the page loaded with.
func (c *Client) seedOrigAttrs(doc js.Value) {
	for _, t := range []struct {
		target headTarget
		el     js.Value
	}{{headHTML, doc.Get("documentElement")}, {headBody, doc.Get("body")}} {
		if t.el.IsNull() || t.el.IsUndefined() {
			continue
		}
		raw := t.el.Call("getAttribute", headBaseAttr)
		if raw.IsNull() {
			continue
		}
		t.el.Call("removeAttribute", headBaseAttr)
		var base map[string]*string
		if err := wire.Unmarshal([]byte(raw.String()), &base); err != nil {
			consoleError("pogo: bad " + headBaseAttr + ": " + err.Error())
			continue
		}
		if c.origAttrs == nil {
			c.origAttrs = map[headKey]*string{}
		}
		for name, v := range base {
			c.origAttrs[headKey{target: t.target, name: name}] = v
		}
	}
}

// applyHeadKey writes one resolved head slot to the live document.
func (c *Client) applyHeadKey(k headKey) {
	doc := js.Global().Get("document")
	switch k.target {
	case headTitle:
		if t := c.head.title(); t != "" && doc.Get("title").String() != t {
			doc.Set("title", t)
		}
	case headHTML, headBody:
		el := doc.Get("documentElement")
		if k.target == headBody {
			el = doc.Get("body")
		}
		cur := el.Call("getAttribute", k.name)
		if _, seen := c.origAttrs[k]; !seen {
			// Not seeded from headBaseAttr, so SSR didn't override it: the
			// live value is the Document's own.
			var orig *string
			if !cur.IsNull() {
				s := cur.String()
				orig = &s
			}
			if c.origAttrs == nil {
				c.origAttrs = map[headKey]*string{}
			}
			c.origAttrs[k] = orig
		}
		want := c.origAttrs[k]
		if e, ok := c.head.top(k); ok {
			want = &e.value
		}
		switch {
		case want == nil:
			if !cur.IsNull() {
				el.Call("removeAttribute", k.name)
			}
		case cur.IsNull() || cur.String() != *want:
			el.Call("setAttribute", k.name, *want)
		}
	}
}

// fetchText GETs urlStr. redirected reports whether fetch followed a redirect.
// Cancelling ctx aborts the request on the wire and returns ctx.Err().
func fetchText(ctx context.Context, urlStr string) (status int, body []byte, redirected bool, err error) {
	type res struct {
		status     int
		body       []byte
		redirected bool
		err        error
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
		redirected := resp.Get("redirected").Truthy()

		onText = js.FuncOf(func(_ js.Value, tArgs []js.Value) any {
			ch <- res{status: status, body: []byte(tArgs[0].String()), redirected: redirected}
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

	abort := js.Global().Get("AbortController").New()
	opts := js.Global().Get("Object").New()
	opts.Set("credentials", "same-origin")
	opts.Set("signal", abort.Get("signal"))
	if extra := rpc.ExtraHeaders(); len(extra) > 0 {
		headers := js.Global().Get("Object").New()
		for k, v := range extra {
			headers.Set(k, v)
		}
		opts.Set("headers", headers)
	}

	js.Global().Call("fetch", urlStr, opts).Call("then", onResp, onRespErr)
	select {
	case <-ctx.Done():
		// abort() rejects whichever promise is pending, which feeds ch; release the
		// callbacks then.
		abort.Call("abort")
		go func() {
			<-ch
			release()
		}()
		return 0, nil, false, ctx.Err()
	case r := <-ch:
		release()
		return r.status, r.body, r.redirected, r.err
	}
}

func consoleError(msg string) {
	js.Global().Get("console").Call("error", msg)
}
