package app

import (
	"encoding/json"
	"strings"

	"goui/ui"
)

// LayoutFunc wraps the active page Node on both server (SSR) and client (WASM).
type LayoutFunc func(c *ui.Ctx, page ui.Node) ui.Node

// PageFunc renders a page given its strongly-typed props.
type PageFunc[P any] func(c *ui.Ctx, props P) ui.Node

// RouteSpec defines a full-stack page route shared between server and WASM client.
type RouteSpec[P any] struct {
	Pattern string
	Title   string
	View    PageFunc[P]
}

// DefineRoute declares a typed page route.
func DefineRoute[P any](pattern, title string, view PageFunc[P]) RouteSpec[P] {
	return RouteSpec[P]{
		Pattern: pattern,
		Title:   title,
		View:    view,
	}
}

// RouterState is provided via RouterContext to all components inside Layout and pages.
type RouterState struct {
	Path     string
	Params   map[string]string
	Loading  bool
	Navigate func(path string)
}

// RouterContext exposes the active route and navigation helper to components.
var RouterContext = ui.NewContext(RouterState{Path: "/"})

// UseRouter reads the current RouterState inside any component.
func UseRouter(c *ui.Ctx) RouterState {
	return c.UseContext(RouterContext)
}

type linkProps struct {
	href  string
	items []ui.Item
}

func linkComponent(c *ui.Ctx, p linkProps) ui.Node {
	router := UseRouter(c)
	all := make([]ui.Item, 0, len(p.items)+2)
	all = append(all, ui.Href(p.href), ui.OnClickEvent(func(e ui.Event) {
		if router.Navigate != nil {
			e.PreventDefault()
			router.Navigate(p.href)
		}
	}))
	all = append(all, p.items...)
	return ui.A(all...)
}

// Link renders an <a> element that works as a normal link in SSR HTML and intercepts
// clicks for instant client-side navigation once hydrated in WASM.
func Link(href string, items ...ui.Item) ui.Node {
	return ui.C(linkComponent, linkProps{
		href:  href,
		items: items,
	})
}

// PageData is the wire payload serialized into SSR HTML (<script id="__GOUI_DATA__">)
// and returned by /_goui/data during client-side navigation.
type PageData struct {
	Path   string            `json:"path"`
	Title  string            `json:"title"`
	Params map[string]string `json:"params,omitempty"`
	Props  json.RawMessage   `json:"props"`
}

// Manifest describes hashed assets emitted by `goui build`.
type Manifest struct {
	WasmPath     string            `json:"wasmPath"`
	WasmExecPath string            `json:"wasmExecPath"`
	AssetMap     map[string]string `json:"assetMap,omitempty"`
}

// MatchPattern matches a URL path against a route pattern supporting static segments
// and :param captures (e.g. "/todos/:id").
func MatchPattern(pattern, path string) (map[string]string, bool) {
	pat := cleanPath(pattern)
	p := cleanPath(path)

	if pat == p {
		return nil, true
	}

	patParts := splitPath(pat)
	pathParts := splitPath(p)
	if len(patParts) != len(pathParts) {
		return nil, false
	}

	var params map[string]string
	for i := range patParts {
		seg := patParts[i]
		if strings.HasPrefix(seg, ":") {
			if params == nil {
				params = make(map[string]string)
			}
			params[seg[1:]] = pathParts[i]
			continue
		}
		if seg != pathParts[i] {
			return nil, false
		}
	}
	return params, true
}

func cleanPath(p string) string {
	if idx := strings.IndexByte(p, '?'); idx >= 0 {
		p = p[:idx]
	}
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func splitPath(p string) []string {
	if p == "/" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(p, "/"), "/")
}
