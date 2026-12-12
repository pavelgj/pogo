package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

// LayoutFunc wraps the active page Node on both server (SSR) and client (WASM).
type LayoutFunc func(c *ui.Ctx, page ui.Node) ui.Node

// PageFunc renders a page given its strongly-typed props.
type PageFunc[P any] func(c *ui.Ctx, props P) ui.Node

// Head describes per-page <head> metadata rendered during SSR and synced on client navigation.
//
// Meta keys with an Open Graph style prefix (og:, article:, profile:, fb:) are rendered as
// <meta property=...>; all other keys use <meta name=...>.
type Head struct {
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// headMetaAttr marks <meta> tags owned by pogo so client navigation can replace them
// without touching tags the app put in the document itself.
const headMetaAttr = "data-pogo-head"

type metaTag struct {
	Attr    string // "name" or "property"
	Key     string
	Content string
}

// metaTags flattens Head into the managed <meta> tags in a stable order. Shared by SSR and
// the WASM client so both sides emit identical tags.
func (h Head) metaTags() []metaTag {
	var tags []metaTag
	if h.Description != "" {
		tags = append(tags, metaTag{Attr: "name", Key: "description", Content: h.Description})
	}
	keys := make([]string, 0, len(h.Meta))
	for k := range h.Meta {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		tags = append(tags, metaTag{Attr: metaAttrName(k), Key: k, Content: h.Meta[k]})
	}
	return tags
}

func metaAttrName(key string) string {
	for _, p := range []string{"og:", "article:", "profile:", "fb:"} {
		if strings.HasPrefix(key, p) {
			return "property"
		}
	}
	return "name"
}

// RouteSpec defines a full-stack page route shared between server and WASM client.
type RouteSpec[P any] struct {
	Pattern string
	Title   string
	View    PageFunc[P]
	HeadFn  func(P) Head
}

// DefineRoute declares a typed page route.
func DefineRoute[P any](pattern, title string, view PageFunc[P]) RouteSpec[P] {
	return RouteSpec[P]{
		Pattern: pattern,
		Title:   title,
		View:    view,
	}
}

// WithHead attaches a dynamic Head builder computed from the route's loaded props.
func (r RouteSpec[P]) WithHead(fn func(P) Head) RouteSpec[P] {
	r.HeadFn = fn
	return r
}

// Route is any RouteSpec with its prop type erased, so routes with different props can
// share one list. It is sealed: only RouteSpec implements it.
type Route interface {
	entry() routeEntry
}

// routeEntry is the type-erased form of a RouteSpec used by the WASM router.
type routeEntry struct {
	pattern string
	title   string
	render  func(props wire.RawMessage) (ui.Node, error)
}

func (r RouteSpec[P]) entry() routeEntry {
	return routeEntry{
		pattern: r.Pattern,
		title:   r.Title,
		render: func(raw wire.RawMessage) (ui.Node, error) {
			var props P
			if len(raw) > 0 {
				if err := wire.Unmarshal(raw, &props); err != nil {
					return ui.Empty(), fmt.Errorf("decode route props for %s: %w", r.Pattern, err)
				}
			}
			return ui.C(r.View, props), nil
		},
	}
}

// Routes lists every page route of an app in one place. Give the same list to both
// sides so a route can't end up wired on only one of them:
//
//	var Routes = app.Routes(HomeRoute, TodosRoute) // shared
//	client.Register(shared.Routes...)              // client
//	app.NewServer(app.ServerConfig{Routes: shared.Routes}) // server: validates HandleRoute coverage
//
// Duplicate patterns panic.
func Routes(routes ...Route) []Route {
	seen := make(map[string]bool, len(routes))
	for _, r := range routes {
		p := cleanPath(r.entry().pattern)
		if seen[p] {
			panic("pogo: app.Routes lists " + p + " twice")
		}
		seen[p] = true
	}
	return routes
}

// AppDataSpec defines typed global data (such as the signed-in user) loaded on
// every SSR request and client-side navigation and shared with Layout and all pages.
// An app can define several specs; each is keyed by its name in the page payload.
type AppDataSpec[T any] struct {
	name string
	ctx  *ui.Context[T]
}

// DefineAppData declares a typed global AppDataSpec shared between server and client.
// name keys the value in the page payload, so it must be unique within the app and
// identical on both sides (declare the spec once in shared code).
func DefineAppData[T any](name string) AppDataSpec[T] {
	if name == "" {
		panic("pogo: DefineAppData requires a non-empty name")
	}
	var zero T
	return AppDataSpec[T]{name: name, ctx: ui.NewContext(zero)}
}

// Name returns the key the spec uses in the page payload.
func (s AppDataSpec[T]) Name() string { return s.name }

// Provide wraps children with a specific AppData value (primarily for pure-Go uitest tests).
func (s AppDataSpec[T]) Provide(val T, children ...ui.Node) ui.Node {
	return s.ctx.Provide(val, children...)
}

// UseAppData reads the global AppData value inside Layout or any descendant component.
func UseAppData[T any](c *ui.Ctx, spec AppDataSpec[T]) T {
	return c.UseContext(spec.ctx)
}

// RouterState is provided via RouterContext to all components inside Layout and pages.
// Outside a Client (SSR, uitest) the navigation funcs are no-ops unless a test provides
// its own via RouterContext.Provide.
type RouterState struct {
	Path     string
	RawQuery string
	Query    Query
	Params   map[string]string
	Loading  bool
	// Navigate and Replace move within the app: url must be a same-origin path
	// ("/todos?filter=done") or a query on the current path ("?filter=done", or ""
	// for no query, which is what an empty Query.String() returns).
	// Anything else (external or "javascript:" URLs) is ignored with a console
	// error, so passing user input such as ?next= can't redirect off-site.
	// Pass app.Shallow() to update only the query without running the loader.
	Navigate func(url string, opts ...NavOption)
	Replace  func(url string, opts ...NavOption)
	Reload   func()
}

// QueryParam returns the first value for query parameter key, or "".
func (r RouterState) QueryParam(key string) string {
	vals := r.Query[key]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}

// RouterContext exposes the active route and navigation helpers to components.
// Tests can provide their own state to observe navigation:
//
//	var went string
//	app.RouterContext.Provide(app.RouterState{Path: "/login", Navigate: func(u string, _ ...app.NavOption) { went = u }}, ui.C(LoginPage, props))
var RouterContext = ui.NewContext(RouterState{
	Path:     "/",
	Navigate: func(string, ...NavOption) {},
	Replace:  func(string, ...NavOption) {},
	Reload:   func() {},
})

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
		if router.Navigate == nil || !isLocalPath(p.href) {
			return
		}
		// Let the browser handle Cmd/Ctrl/Shift/Alt clicks and non-left mouse buttons (e.g. open in new tab).
		if e.HasModifier() || e.Button != 0 {
			return
		}
		e.PreventDefault()
		router.Navigate(p.href)
	}))
	all = append(all, p.items...)
	return ui.A(all...)
}

// Link renders an <a> element that works as a normal link in SSR HTML and intercepts
// plain left-clicks on internal paths for instant client-side navigation once hydrated.
func Link(href string, items ...ui.Item) ui.Node {
	return ui.C(linkComponent, linkProps{
		href:  href,
		items: items,
	})
}

// PageData is the wire payload serialized into SSR HTML (<script id="__POGO_DATA__">)
// and returned by /_pogo/data during client-side navigation.
type PageData struct {
	Path     string            `json:"path"`
	RawQuery string            `json:"rawQuery,omitempty"`
	Title    string            `json:"title,omitempty"`
	Head     Head              `json:"head,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
	Props    wire.RawMessage   `json:"props,omitempty"`
	// AppData holds each AppDataSpec value keyed by spec name.
	AppData  map[string]wire.RawMessage `json:"appData,omitempty"`
	Redirect string                     `json:"redirect,omitempty"`
	// Status and Error describe a failed load (404, StatusError, ...), both for SSR error
	// pages and /_pogo/data. AppData
	// is still populated so the client renders its error view with fresh global data.
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
	// Routes lists the server's route patterns. Only sent with SSR pages in dev mode, so
	// the client can report routes it was never given.
	Routes []string `json:"routes,omitempty"`
}

// Manifest describes hashed assets emitted by `pogo build`.
type Manifest struct {
	WasmPath     string            `json:"wasmPath"`
	WasmExecPath string            `json:"wasmExecPath"`
	AssetMap     map[string]string `json:"assetMap,omitempty"`
}

// RedirectError signals an HTTP redirect from a route loader (302 by default).
type RedirectError struct {
	Code     int
	Location string
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("redirect (%d) to %s", e.Code, e.Location)
}

// Redirect returns a 302 redirect error from a route loader. location must be a
// same-origin path ("/login") or an absolute http(s) URL; anything else fails the
// request with a 500. For locations taken from the request (?next=), use
// SafeRedirectPath so users can't be sent off-site:
//
//	return props, app.Redirect(app.SafeRedirectPath(r.URL.Query().Get("next"), "/"))
func Redirect(location string) error {
	return &RedirectError{Code: 302, Location: location}
}

// RedirectStatus returns a redirect error with an explicit 3xx status code. See
// Redirect for the allowed locations.
func RedirectStatus(code int, location string) error {
	return &RedirectError{Code: code, Location: location}
}

// RouteError signals an HTTP status error (such as 404 Not Found) from a route loader.
type RouteError struct {
	Status  int
	Message string
}

func (e *RouteError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

// NotFound returns a 404 error from a route loader, rendering the configured NotFoundView.
func NotFound() error {
	return &RouteError{Status: 404, Message: "Page not found"}
}

// StatusError returns a custom HTTP status error from a route loader.
func StatusError(status int, msg string) error {
	return &RouteError{Status: status, Message: msg}
}

// MatchPattern matches a URL path against a route pattern supporting static segments
// and :param captures (e.g. "/todos/:id"). Path segments are percent-decoded first,
// the same way the server routes, so "/%61dmin" matches "/admin" on both sides and
// "/files/a%2Fb" captures "a/b".
func MatchPattern(pattern, path string) (map[string]string, bool) {
	pat := cleanPath(pattern)
	p := cleanPath(path)

	if pat == p {
		return nil, true
	}

	return matchSegments(splitPath(pat), unescapeSegments(splitPath(p)))
}

// unescapeSegments percent-decodes each path segment in place. A segment with a
// malformed escape is left as is (net/http would have rejected the request anyway).
func unescapeSegments(segs []string) []string {
	for i, seg := range segs {
		if strings.IndexByte(seg, '%') < 0 {
			continue
		}
		var b strings.Builder
		b.Grow(len(seg))
		ok := true
		for j := 0; j < len(seg); j++ {
			if seg[j] != '%' {
				b.WriteByte(seg[j])
				continue
			}
			if j+2 >= len(seg) {
				ok = false
				break
			}
			hi, ok1 := fromHex(seg[j+1])
			lo, ok2 := fromHex(seg[j+2])
			if !ok1 || !ok2 {
				ok = false
				break
			}
			b.WriteByte(hi<<4 | lo)
			j += 2
		}
		if ok {
			segs[i] = b.String()
		}
	}
	return segs
}

func matchSegments(patParts, pathParts []string) (map[string]string, bool) {
	if len(patParts) != len(pathParts) {
		return nil, false
	}
	var params map[string]string
	for i, seg := range patParts {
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

// isLocalPath reports whether p is an origin-relative URL ("/x", "/x?y") that a
// browser can't resolve to another origin: a single leading "/", no backslashes in
// the path and no ASCII control characters. Browsers treat "\" like "/" in the path
// and silently drop tabs and newlines, so "/\evil.example" and "/\t/evil.example"
// both mean "//evil.example". A "\" in the query or fragment is just data.
func isLocalPath(p string) bool {
	if p == "" || p[0] != '/' || (len(p) > 1 && p[1] == '/') {
		return false
	}
	inPath := true
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c < 0x20 || c == 0x7f:
			return false
		case c == '?' || c == '#':
			inPath = false
		case c == '\\' && inPath:
			return false
		}
	}
	return true
}

// SafeRedirectPath returns raw if it is a same-origin path ("/account?tab=2") and
// fallback otherwise. Use it on redirect targets that come from users, such as a
// ?next= parameter after login: it rejects "https://evil.example", "//evil.example",
// "/\evil.example" and "javascript:" URLs, all of which a browser would follow
// off-site or execute.
func SafeRedirectPath(raw, fallback string) string {
	if isLocalPath(raw) {
		return raw
	}
	return fallback
}

// isRedirectTarget reports whether loc is allowed in app.Redirect: a local path
// or an absolute http(s) URL chosen by the app.
func isRedirectTarget(loc string) bool {
	return isLocalPath(loc) || isHTTPURL(loc)
}

func isHTTPURL(u string) bool {
	var rest string
	switch {
	case len(u) > 7 && strings.EqualFold(u[:7], "http://"):
		rest = u[7:]
	case len(u) > 8 && strings.EqualFold(u[:8], "https://"):
		rest = u[8:]
	default:
		return false
	}
	for i := 0; i < len(rest); i++ {
		if c := rest[i]; c < 0x20 || c == 0x7f {
			return false
		}
	}
	return rest[0] != '/' && rest[0] != '\\'
}

// SplitURL splits a URL path+query (e.g. "/todos?filter=done#top") into clean path and raw query.
func SplitURL(raw string) (path string, rawQuery string) {
	if idx := strings.IndexByte(raw, '#'); idx >= 0 {
		raw = raw[:idx]
	}
	if idx := strings.IndexByte(raw, '?'); idx >= 0 {
		rawQuery = raw[idx+1:]
		raw = raw[:idx]
	}
	return cleanPath(raw), rawQuery
}

// ParseQuery parses an URL query string without importing net/url (keeps WASM bundles small).
func ParseQuery(rawQuery string) Query {
	rawQuery = strings.TrimPrefix(rawQuery, "?")
	if rawQuery == "" {
		return nil
	}
	out := make(Query)
	for _, pair := range strings.Split(rawQuery, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		k = unescapeQuery(k)
		v = unescapeQuery(v)
		out[k] = append(out[k], v)
	}
	return out
}

func unescapeQuery(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '+':
			b.WriteByte(' ')
		case '%':
			if i+2 < len(s) {
				hi, ok1 := fromHex(s[i+1])
				lo, ok2 := fromHex(s[i+2])
				if ok1 && ok2 {
					b.WriteByte(hi<<4 | lo)
					i += 2
					continue
				}
			}
			b.WriteByte('%')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func fromHex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}

func cleanPath(p string) string {
	if idx := strings.IndexByte(p, '#'); idx >= 0 {
		p = p[:idx]
	}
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
