# pogo API Reference

## `github.com/pavelgj/pogo/ui`

### Core & Control Flow
- `ui.Empty() ui.Node`, `ui.Text(s)`, `ui.Textf(fmt, args...)`, `ui.Fragment(nodes...)`
- `ui.If(cond, node)`, `ui.When(cond, func() Node)`, `ui.IfItem(cond, item)`, `ui.Items(items...)`
- `ui.Map[T](slice, func(item T, idx int) Node) Node` (returns a fragment, so pass it as a child: `ui.Ul(ui.Map(items, func(it Todo, _ int) ui.Node { return ui.Li(ui.Key(it.ID), ui.Text(it.Title)) }))`)
- `ui.Key(k)` (item inside element), `ui.Keyed(k, node)` (wraps any node/component)
- `ui.C(fn, props)`, `ui.C0(fn)`, `ui.Define[P](name, fn)` (reflection-free component handle with `.Render(props)`)
- `ui.NewContext[T](defaultVal)` -> `ctx.Provide(val, children...)` -> `c.UseContext(ctx)`
- `ui.ErrorBoundary(func(err any) Node, children...)`
- `ui.RenderToString(node)`, `ui.RenderTo(w, node)`

### Hooks (methods on `c *ui.Ctx`)
- `c.UseState(initial)` -> `(T, func(T))`
- `c.UseStateFunc(initial)` -> `(T, func(func(T) T))`
- `c.UseMemo(func() T, deps...)` -> `T`
- `c.UseRef(initial)` -> `*ui.Ref[T]` (`.Current`)
- `c.UseDOMRef()` -> `*ui.DOMRef` (`.Focus()`, `.Blur()`, `.ScrollIntoView()`, `.IsMounted()`, `.Node()`; measurement: `.ScrollTop()`, `.SetScrollTop(px)`, `.ScrollHeight()`, `.ClientHeight()`, `.ClientWidth()`, all 0 until mounted, so read them in effects or handlers; `<dialog>`: `.ShowModal()`, `.Close()`)
- `c.UseEffect(func() func(), deps...)` (empty deps = run once on mount)
- `c.UseEffectAlways(func() func())`
- `c.UseHydrated()` -> `bool`: false in SSR and the hydration render, then re-renders with true; true on first render for client-mounted components. Gate browser-only output on it (local times, localStorage, window size) so hydration matches the server HTML.
- `c.UseContext(ctx)` -> `T`
- `c.UseInterval(d, fn)`: calls `fn` every `d` while mounted; `d <= 0` pauses, changing `d` restarts. `c.UseTimeout(d, fn, deps...)`: calls `fn` once, `d` after mount and after each deps change (a debounce). Both always call the latest `fn`, so closures over current state are fine, and both stop on unmount. They run on a timer goroutine; setters are safe there.
- `c.UseDocumentEvent(name, func(ui.Event))`: listens on `document` while mounted (latest fn, removed on unmount). Element handlers that call `StopPropagation` keep bubbling events from it.
- `c.UseHotkey(combo, fn)`: global shortcut, calls `PreventDefault` on a match. Combos are `+`-joined modifiers (`ctrl`, `meta`/`cmd`, `alt`/`option`, `shift`, and `mod` = Cmd on Apple keyboards, Ctrl elsewhere) plus a key compared case-insensitively with `Event.Key` (`"k"`, `"escape"`, `"enter"`, `"arrowdown"`, `"space"`, `"?"`). Modifiers match exactly, except Shift is ignored for symbol keys like `"?"`. While typing in a field (`Event.TargetEditable`) only combos with ctrl, meta, alt or mod fire.
- Hooks must run during render. Calling any hook from an effect, cleanup, event handler or goroutine panics with a message saying so.
- Deps compare with `==` when comparable, so strings, numbers and structs of them are cheap. Slices and maps are deep-compared, except that the same slice passed again (same backing array and length) is equal immediately, so `c.UseMemo(sortRows, rows, sort)` costs nothing until `rows` is reassigned. A slice rebuilt every render (e.g. by `append` or a filter) is walked each time; for large ones, memoize the builder or pass a version number.

```go
c.UseInterval(time.Second, func() { setNow(time.Now()) })
c.UseTimeout(250*time.Millisecond, func() { setQuery(draft) }, draft) // search after typing stops
c.UseHotkey("mod+k", func() { setPaletteOpen(true) })
c.UseHotkey("/", search.Focus) // skipped while typing, so "/" still types in fields

// Native modal: focus trap, ::backdrop, Escape and focus restore come from the browser.
dlg := c.UseDOMRef()
c.UseEffect(func() func() {
	if open {
		dlg.ShowModal()
	} else {
		dlg.Close()
	}
	return nil
}, open)
ui.Dialog(ui.AttachRef(dlg), ui.On("close", func(ui.Event) { setOpen(false) }), ...)

// Log tail that sticks to the bottom unless the user scrolled up.
follow := c.UseRef(true)
c.UseEffect(func() func() {
	if follow.Current {
		box.SetScrollTop(box.ScrollHeight())
	}
	return nil
}, len(lines))
ui.Div(ui.AttachRef(box), ui.On("scroll", func(ui.Event) {
	follow.Current = box.ScrollTop()+box.ClientHeight() >= box.ScrollHeight()-1
}), ...)
```

### Elements & Attributes
- HTML: `El(tag, items...)`, `Div`, `Span`, `P`, `H1`-`H6`, `A`, `Button`, `Input`, `TextArea`, `Label`, `Form`, `Ul`, `Ol`, `Li`, `Nav`, `Header`, `Main`, `Footer`, `Section`, `Article`, `Aside`, `Code`, `Pre`, `Kbd`, `Time`, `Strong`, `Em`, `Small`, `Hr`, `Br`, `Img`, `Table`, `Thead`, `Tbody`, `Tfoot`, `Caption`, `Tr`, `Th`, `Td`, `Select`, `Option`, `Dialog`, `Details`, `Summary`, `Progress`, `Meter`; document-level (for `ServerConfig.Document`): `Html`, `Head`, `Body`, `Meta`, `Link`, `Script`
- SVG (`SVGNamespace`): `ElNS(ns, tag, items...)`, `Svg`, `G`, `Path`, `Circle`, `Rect`, `Line`, `Polyline`, `Polygon` + `ViewBox`, `D`, `Fill`, `Stroke`, `StrokeWidth`, `StrokeLinecap`, `StrokeLinejoin`, `Width`, `Height`, `Cx`, `Cy`, `R`, `X`, `Y`, `Rx`, `Ry`, plus `Defs`, `SvgText`, `X1`, `Y1`, `X2`, `Y2`, `Points`, `Transform`, `VectorEffect`, `PathLength`, `StrokeDasharray`, `PreserveAspectRatio`, `TextAnchor`
- Attributes & props: `Attr(k, v)`, `UnsafeAttr(k, v)`, `BoolAttr(k, on)`, `Class(names...)` (merges multiple calls), `ID`, `Href`, `Src`, `Alt`, `Type`, `Name`, `Placeholder`, `Title`, `Role`, `Style`, `Target`, `Rel`, `Data(k, v)`, `Aria(k, v)`, `Disabled`, `AutoFocus` (also focuses elements mounted later on the client, e.g. a dialog's input), `Required`, `Selected`, `Lang`, `Defer`, `Async`, `Open`, `HtmlFor`, `AutoComplete`, `Spellcheck(bool)`, `TabIndex(int)`, `ColSpan(int)`, `RowSpan(int)`, `DateTime`, `Min`/`Max`/`Step` (strings, since inputs also take dates), `Value` (controlled), `Checked` (controlled), `UnsafeHTML(raw)`, `AttachRef(domRef)`
- Name and URL safety: `El`/`ElNS`/`Attr`/`BoolAttr` (and `Data`/`Aria` keys) panic on names that aren't plain ASCII tag/attribute names, and `Attr`/`BoolAttr` panic on any `on*` name (inline JS handlers); use `ui.On(event, fn)` / `ui.OnClick` instead. `Href`, `Src` and `Attr` on `href`/`src`/`action`/`formaction`/`xlink:href`/`data` (`<object data>`) replace `javascript:`, `vbscript:` and non-media `data:` URLs with `ui.BlockedURL` (`data:image/png` etc. still work). `Attr("srcdoc", ...)` panics, since an iframe's `srcdoc` is raw HTML running with the page's origin.
- `UnsafeAttr(k, v)`: escape hatch for trusted values. It still validates the name syntax but skips the `on*`/`srcdoc` checks and URL sanitizing, e.g. `ui.El("iframe", ui.UnsafeAttr("srcdoc", trustedHTML), ui.Attr("sandbox", ""))`. Never pass user input.

### Events
- `On(eventName, func(ui.Event))` (works for custom Web Component events too)
- `OnClick(func())`, `OnClickEvent(func(ui.Event))`, `OnInput(func(string))`, `OnChange(func(string))`, `OnCheck(func(bool))`, `OnSubmit(func())` (auto-calls `PreventDefault()`), `OnSubmitEvent(func(ui.Event))`, `OnKeyDown(func(string))`, `OnKeyDownEvent(func(ui.Event))` (modifiers, `PreventDefault`), `OnKeyUp(func(string))`, `OnFocus(func())`, `OnBlur(func())`, `OnMouseEnter(func())`, `OnMouseLeave(func())`
- `ui.Event` fields: `Type`, `Value`, `Checked`, `Key`, `Button`, `CtrlKey`, `MetaKey`, `ShiftKey`, `AltKey`, `ClientX`/`ClientY` (viewport), `OffsetX`/`OffsetY` (relative to the innermost element under the pointer, which may be a child of the one with the handler), `TargetEditable` (keyboard events from an input, textarea, select or contenteditable); methods: `PreventDefault()`, `StopPropagation()`, `HasModifier()`
- For app-wide shortcuts use `c.UseHotkey` (see Hooks). `OnKeyDownEvent` only sees keys while focus is inside the element:

```go
ui.Input(ui.OnKeyDownEvent(func(e ui.Event) {
	if e.Key == "Enter" && e.HasModifier() {
		e.PreventDefault()
		submit()
	}
}), ...)
```

- Hydration patches attributes that differ between the SSR markup and the first client render (and removes extra ones), so markup that depends on client-only state still ends up correct. Under `pogo dev` each mismatch logs a console warning; fix them, since text and structure mismatches are not patched.
- Local time: the WASM runtime (Go and TinyGo) sets `time.Local` to the browser's UTC offset once at startup, as a fixed zone: no DST transitions, so a date across a DST boundary formats with today's offset. Server and browser zones usually differ too, so format local times after mount (state set in an effect) rather than during the first render, or hydration leaves the server's text in place.

## `github.com/pavelgj/pogo/app`

- `app.DefineRoute(pattern, title, viewFn)` -> `RouteSpec[P]` (supports `:param` segments)
- `app.Routes(routes...)` -> `[]Route`: the route list shared by `client.Register(routes...)` and `ServerConfig.Routes`. Panics on duplicate patterns. With `ServerConfig.Routes` set, `srv.HandleRoute` panics for an unlisted route and `srv.Handler()`/`ListenAndServe()` panics if a listed route has no handler (pass a nil loader for prop-less pages).

```go
var Routes = app.Routes(HomeRoute, TodosRoute, TodoDetailRoute) // shared/routes.go

srv := app.NewServer(app.ServerConfig{Layout: shared.Layout, Routes: shared.Routes})
client.Register(shared.Routes...)
```

- Client safety net for routes the server serves but the client lacks: a console error (plus the overlay under `pogo dev`, which also diffs the full route lists on load), no hydration on that page (SSR markup stays intact), and a full page load instead of SPA navigation. SSR error pages carry `Status`/`Error` in the payload, so the client hydrates the same error view.
- `route.WithHead(func(P) app.Head)` (`Head{Title, Description, Meta}`). `Meta` keys prefixed `og:`, `article:`, `profile:`, `fb:` render as `<meta property=...>`, others as `<meta name=...>`; client navigation replaces them.
- `app.Link(href, items...)` (passes through modifier clicks, non-left clicks, and external URLs)
- `app.UseRouter(c)` -> `RouterState{Path, RawQuery, Query, Params, Loading, Navigate, Replace, Reload}` + `.QueryParam(key)`. `Navigate`/`Replace` (`func(url string, opts ...app.NavOption)`) accept same-origin paths (`"/todos?f=1"`) or a query on the current path (`"?f=1"`, or `""` for none); other URLs are ignored with a console error. `Query` is an `app.Query` (`map[string][]string`) with `.Get(k)`, `.With(k, vals...)` (no vals removes `k`), `.Without(keys...)` and `.String()` (`"?a=1&b=2"` with sorted keys, `""` when empty); `With`/`Without` return copies. Pass `app.Shallow()` to change only the query without running the loader (Props stay; falls back to a normal navigation if the path differs):

```go
router.Replace(router.Query.With("sort", "cpu").Without("page").String(), app.Shallow())
```

 Outside a Client (SSR, uitest) `Navigate`/`Replace`/`Reload` are no-ops; to assert on navigation in tests, provide your own state:

```go
var went string
screen := uitest.Mount(app.RouterContext.Provide(
	app.RouterState{Path: "/login", Navigate: func(u string, _ ...app.NavOption) { went = u }},
	ui.C(LoginPage, LoginProps{}),
))
```

- Navigations don't queue: a newer one aborts the in-flight `/_pogo/data` fetch (the loader's `ctx` is cancelled) and a stale response never commits. Navigating to the current URL is a no-op, except after a failed load, where it retries (replacing the history entry).

- `app.DefineAppData[T](name)` -> `AppDataSpec[T]` (`.Provide(val, children...)`), `app.UseAppData(c, spec)`. Several specs can coexist; `name` keys the value in the page payload and must be unique. Register each spec on both sides (`srv.HandleAppData` panics on duplicates). App data is also sent with 404/error responses, so error views see fresh values.

```go
var SessionData = app.DefineAppData[Session]("session")
var FlagsData   = app.DefineAppData[Flags]("flags")

srv.HandleAppData(SessionData, loadSession) // loaders run in order; an error or app.Redirect short-circuits
srv.HandleAppData(FlagsData, loadFlags)
client.RegisterAppData(SessionData)
client.RegisterAppData(FlagsData)
```

- `app.UseSetAppData(c, spec)` -> `func(T)`: replaces the value on the client so every `UseAppData` reader re-renders, without a round trip. The client keeps it until the next server payload for the spec (non-shallow navigation, `Reload`, back/forward), which replaces it with the loader's value, so persist on the server too. A navigation already in flight keeps the client value. No-op on the server and in uitest (use `spec.Provide`).

```go
setPrefs := app.UseSetAppData(c, PrefsData)
save := rpc.UseMutation(c, SavePrefsRPC)
save.Run(Prefs{Theme: "light"}, setPrefs) // RPC writes the cookie, setter updates the UI
```

- Document head and attributes from components (all render in SSR and update on the client; the innermost mounted caller wins, and unmounting restores the next one; `""` means no opinion, so call them unconditionally):
  - `app.UseRootAttr(c, name, value)` / `app.UseBodyAttr(c, name, value)`: attributes on `<html>` / `<body>`. With no caller left, the Document's own value comes back (or the attribute is removed if the Document didn't set it), also on a page that SSR rendered with the override. The value replaces the attribute, `class` included (no merging), so prefer `data-*` for page state: `app.UseBodyAttr(c, "data-modal", "open")` plus `body[data-modal=open]` in CSS.
  - `app.UseTitle(c, title)`: overrides the route title (`DefineRoute`, `Head.Title`).
  - `app.UseTitleTemplate(c, func(string) string)`: formats every title, including error pages; re-applied after each render of the caller, so it can close over app data. Empty titles stay empty.

```go
func Layout(c *ui.Ctx, page ui.Node) ui.Node {
	prefs := app.UseAppData(c, PrefsData)
	app.UseRootAttr(c, "data-theme", prefs.Theme)
	app.UseTitleTemplate(c, func(t string) string { return t + " - myapp" })
	// ...
}

func EditorPage(c *ui.Ctx, p EditorProps) ui.Node {
	dirty, _ := c.UseState(false)
	title := ""
	if dirty {
		title = "* " + p.Doc.Name
	}
	app.UseTitle(c, title) // "* notes - myapp" while dirty, the route title otherwise
	// ...
}
```
- Loader helpers & errors: `app.Param(r, "id")`, `app.ResponseWriter(ctx)`, `app.SetCookie(ctx, cookie)`, `app.SetHeader(ctx, k, v)`, `app.Redirect(loc)`, `app.RedirectStatus(code, loc)`, `app.NotFound()`, `app.StatusError(code, msg)`
- `app.Redirect` locations must be a path (`"/login"`) or an absolute http(s) URL (others fail with a 500). For user-supplied targets use `app.SafeRedirectPath(raw, fallback)`, which returns `raw` only for same-origin paths:

```go
next := app.SafeRedirectPath(r.URL.Query().Get("next"), "/") // rejects //evil, /\evil, https://evil, javascript:
return props, app.Redirect(next)
```
- Server: `app.NewServer(ServerConfig{Addr, Layout, Stylesheets, PublicDir, DistDir, DistFS, DevMode, NotFoundView, ErrorView, Routes, Document, MaxBodyBytes, CrossOriginProtection, DisableCrossOriginProtection})`, `srv.Use(mw)`, `app.IsDataRequest(r)`, `srv.HandleAppData(spec, loader)`, `srv.HandleRoute(route, loader)`, `srv.HandleRPC(ep, handler)`, `srv.Mux()`, `srv.Handler()`, `srv.ListenAndServe()`
- `ServerConfig.Document func(c *ui.Ctx, d app.DocumentParts) ui.Node` customizes the HTML document: `<html>`/`<body>` attributes and extra `<head>` tags (favicon, fonts, CDN scripts, analytics). It runs server-side only (never hydrated) inside the request's app data and router providers, so `app.UseAppData` works (e.g. a theme class from the session). It must render `d.App` and `d.Scripts` (the response is a 500 otherwise); put `d.Head` (charset, viewport, title, managed meta, `Stylesheets`) in `<head>`, and spread `d.HTMLAttrs` / `d.BodyAttrs` (from `UseRootAttr` / `UseBodyAttr`) on `<html>` / `<body>`. `d.Asset("/public/x")` returns the content-hashed URL in prod. Nil renders the default document.

```go
Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
	return ui.Html(ui.Lang("en"), d.HTMLAttrs,
		ui.Head(d.Head,
			ui.Link(ui.Rel("icon"), ui.Href(d.Asset("/public/favicon.svg"))),
			ui.Script(ui.Src("https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4")),
			ui.Script(ui.UnsafeHTML(analyticsJS)), // inline JS: UnsafeHTML, not ui.Text
		),
		ui.Body(ui.Class("bg-slate-950"), d.BodyAttrs, d.App, d.Scripts),
	)
},
```

- Client (`//go:build js && wasm`): `app.NewClient(layout)`, `client.SetNotFoundView(fn)`, `client.SetErrorView(fn)`, `client.RegisterAppData(spec)`, `client.Register(routes...)`, `client.Hydrate("#app")`
- Client docs only show up under the WASM build: `GOOS=js GOARCH=wasm go doc github.com/pavelgj/pogo/app.Client`

```go
// Shared by ServerConfig and the client setters:
NotFoundView func(c *ui.Ctx, path string) ui.Node
ErrorView    func(c *ui.Ctx, status int, msg string) ui.Node

// Standard net/http middleware. Client-side navigations fetch /_pogo/data?path=/admin,
// but middleware sees them as /admin (same r.URL as a full page load), so path checks
// cover both. app.IsDataRequest(r) tells them apart.
srv.Use(func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/admin") && !isAdmin(r) {
			http.Redirect(w, r, "/login", http.StatusFound) // navigations fall back to a full load
			return
		}
		next.ServeHTTP(w, r)
	})
})
```

- If middleware answers a navigation fetch with anything but pogo's JSON (a redirect, a plain 403), the client falls back to a full page load of the target URL.
- Security defaults: `srv.Handler()` wraps everything in `http.CrossOriginProtection` (cross-site POST/PUT/DELETE get 403; set `ServerConfig.CrossOriginProtection` to add trusted origins, or `DisableCrossOriginProtection`). Outside `DevMode`, untyped loader and RPC errors reach the client as a generic "Internal server error" (details are logged); use `app.StatusError` / `rpc.StatusError` for messages meant for users. Panics anywhere in the chain become a logged 500 (JSON for navigation fetches and RPCs, so a panicking loader still renders the ErrorView on client navigation). Every response gets `X-Content-Type-Options: nosniff`. `ListenAndServe` sets `ReadHeaderTimeout`/`IdleTimeout`; serve `srv.Handler()` with your own `http.Server` for other timeouts.
- Caching: SSR pages default to `Cache-Control: private, no-cache` and RPC responses to `no-store`. Opt into shared caching per page or endpoint with `app.SetHeader(ctx, "Cache-Control", "public, max-age=60")` in the loader/handler (or set it in middleware).
- Canonical paths: page URLs with a trailing slash get a `308` to the slash-less path (`/vault/?x=1` to `/vault?x=1`; navigation fetches get a JSON redirect), so middleware can compare `r.URL.Path` exactly. Percent-escapes are decoded before matching on both server and client (`/%61dmin` is `/admin`, `/files/a%2Fb` gives `:name` = `a/b`).
- DevMode on a loopback listener answers only to loopback `Host` headers (`localhost`, `*.localhost`, `127.0.0.1`, `[::1]`), blocking DNS rebinding.

- Static files: `/public/<file>` serves the original with `Cache-Control: no-cache`. Prod builds also emit content-hashed copies served as `immutable`; reach them through `ServerConfig.Stylesheets` (rewritten automatically) rather than hardcoding hashed names. Dotfiles and dot-directories (`.DS_Store`, `.env`, `.git/`) are never shipped by `pogo build` and are 404 in dev and prod; `.well-known/` is the exception. Directories are 404 (no listings). Symlinks are 404 too, since `pogo build` doesn't copy them, so dev serves what prod will.

## `github.com/pavelgj/pogo/rpc` & `wire`

- `rpc.Define[Req, Resp](method, path)` -> `Endpoint[Req, Resp]`. `method` must be `GET`, `POST`, `PUT`, `PATCH` or `DELETE` (panics otherwise). GET endpoints skip the JSON Content-Type check and cross-origin protection, so they must not have side effects.
- `ep.Call(ctx, req)` -> `(Resp, error)`
- `rpc.UseMutation(c, ep)` -> `*Mutation[Req, Resp]` (`.Pending`, `.Err`, `.Run(req, onSuccess)`, `.Cancel()`). Unmounting cancels calls in flight and skips their `onSuccess`.
- `rpc.UseQuery(c, ep, req, opts...)` -> `*Query[Resp]` (`.Data`, `.Err`, `.Loading`, `.Fetching`, `.Refetch()`): fetches on mount and whenever `req` changes (compared like deps), keeping the previous `Data` while the new one loads. A newer fetch cancels the older one, so out-of-order responses never land. `rpc.QueryOptions[Resp]{Initial: &loaderData, Interval: 2 * time.Second}`: `Initial` seeds `Data` and skips the first fetch; `Interval` polls, pausing while the tab is hidden.

```go
procs := rpc.UseQuery(c, shared.ProcessesRPC, shared.ProcessFilter{Sort: sort},
	rpc.QueryOptions[shared.ProcessList]{Initial: &props.Procs, Interval: 2 * time.Second})
```

- GET endpoints send the request as `?q=<url-encoded JSON>` (`curl 'localhost:3000/api/search?q=%7B%22term%22%3A%22go%22%7D'`). Non-GET endpoints need `Content-Type: application/json`, so a bare `curl -d '{...}'` gets a 415; add `-H 'Content-Type: application/json'`.
- `rpc.StatusError(status, msg)` / `*rpc.HTTPError` (`Status`, `Message`)
- `rpc.ResponseWriter(ctx)`, `rpc.SetCookie(ctx, cookie)`, `rpc.SetHeader(ctx, k, v)`
- `rpc.SetHeaderProvider(func() map[string]string)` (attaches custom headers on both RPC and `/_pogo/data` calls)
- `srv.HandleRPC` answers other methods on the same path with JSON `405` and an `Allow` header.
- RPC requests (other than GET/HEAD) must send `Content-Type: application/json` (`415` otherwise; `ep.Call` does this), carry exactly one JSON value (`400` on trailing data), and fit in `ServerConfig.MaxBodyBytes` (default 1 MiB, `413`). GET/HEAD requests are read from `?q=` only: a request body gets a `400`, and a `?q=` larger than `MaxBodyBytes` a `413`. Untyped handler errors are `500`. `rpc.HandleWithOptions(mux, ep, fn, rpc.HandlerOptions{MaxBodyBytes, ExposeErrors})` does the same on a plain `http.ServeMux`.
- `rpc.Mock(t, ep, handler)` (test mock; runs mocked `UseMutation` and `UseQuery` fetches synchronously; works natively and under `GOOS=js GOARCH=wasm` tests)
- `rpc.DefineStream[Req, Chunk, Resp](method, path)` -> `StreamEndpoint[Req, Chunk, Resp]` for streaming responses (LLM tokens, progress, long exports). The handler sends any number of chunks, then returns a final `Resp` (`struct{}` if there is none). Requests travel like `Define`'s; the response is `text/event-stream`. Register with `srv.HandleStream` (or `rpc.HandleStream` / `rpc.HandleStreamWithOptions` on a plain mux).

```go
// shared/
var ChatRPC = rpc.DefineStream[ChatReq, ChatChunk, ChatResp]("POST", "/api/chat")

// server: send fails (and ctx is cancelled) once the client goes away.
srv.HandleStream(shared.ChatRPC, func(ctx context.Context, req shared.ChatReq, send func(shared.ChatChunk) error) (shared.ChatResp, error) {
	for v, err := range chatFlow.Stream(ctx, req) { // Genkit streaming flow
		if err != nil {
			return shared.ChatResp{}, err
		}
		if v.Done {
			return v.Output, nil
		}
		if err := send(v.Stream); err != nil {
			return shared.ChatResp{}, err
		}
	}
	return shared.ChatResp{}, nil
})

// component: chunks go into your own state; use a functional update.
text, updateText := c.UseStateFunc("")
chat := rpc.UseStream(c, shared.ChatRPC)
send := func() {
	updateText(func(string) string { return "" })
	chat.Run(shared.ChatReq{Prompt: prompt}, func(ch shared.ChatChunk) {
		updateText(func(prev string) string { return prev + ch.Text })
	}, func(r shared.ChatResp) { setSession(r.SessionID) })
}
// chat.Pending, chat.Err, chat.Cancel() (aborts the request; the handler's send fails)

// anywhere else (tests, CLIs): onChunk runs on the calling goroutine.
resp, err := shared.ChatRPC.Stream(ctx, req, func(ch shared.ChatChunk) { fmt.Print(ch.Text) })
```

- Stream errors: an error returned before the first `send` is a normal JSON error with its real status (`*rpc.HTTPError`, same masking as `HandleRPC`); after it, the status and message arrive in-band and surface as the same `*rpc.HTTPError`. Panics are recovered into a 500. A stream cut off without a result is an error wrapping `io.ErrUnexpectedEOF`. `rpc.SetCookie`/`SetHeader` only work before the first `send`. Idle streams get an SSE keepalive comment every 15s, counted from when the handler starts, so a handler that stays silent that long commits the `200` headers and later errors arrive in-band. The client rejects any single SSE event over 8 MiB. `ListenAndServe` sets no `WriteTimeout`; behind your own `http.Server`, don't set a short one.
- `rpc.MockStream(t, ep, handler)` mocks a stream with `HandleStream`'s handler signature; mocked `UseStream` runs synchronously, so all chunks and the result have landed when `Run` returns.
- `wire.Marshal(v)`, `wire.Unmarshal(data, &dst)`, `wire.RawMessage`. Output matches `encoding/json` on every target: `json` tags (`omitempty`, `omitzero`, `,string`), embedded structs, `[]byte` as base64, full-precision `int64`/`uint64`, `Marshaler`/`TextMarshaler`, `null` zeroing pointers/slices/maps, and type-mismatch errors. WASM uses a pure-Go codec (no `encoding/json`) that rejects payloads nested deeper than 1000 levels (64 under TinyGo, whose fixed 64KB stacks would otherwise overflow).

## `github.com/pavelgj/pogo/jsi`

Typed bridge to JavaScript. Compiles everywhere; off the browser every `Value` operation panics, except the zero-value predicates (`IsUndefined`, `IsNull`, `Truthy`, `Type`). The hooks are inert without a DOM: SSR, native uitest and WASM tests under Node (`UseScript` never reports loaded), so ready-gated effects are safe in component tests. `jsi.Available()` reports browser WASM.

- `jsi.Global()`, `jsi.Undefined()`, `jsi.Null()`, `jsi.Node(domRef)` (mounted element or undefined)
- `jsi.ValueOf(x)`: nil, bool, numbers, string, `Value`, `Func`, slices/arrays, string-keyed maps (nested); structs panic, use `jsi.Obj` (`map[string]any`). Nil slices/maps become `[]`/`{}` (not `null`); a `"__proto__"` key becomes an own property; nesting deeper than 1000 levels (32 under TinyGo), e.g. a cyclic map, panics. Arguments to `Call`/`New`/`Invoke`/`Set` and `Func` return values convert the same way.
- `jsi.Value`: `.Get(k)`, `.Set(k, x)`, `.Delete(k)`, `.Index(i)`, `.SetIndex(i, x)`, `.Len()`, `.Call(m, args...)`, `.Invoke(args...)`, `.New(args...)`, `.String()`, `.Int()`, `.Float()`, `.Bool()`, `.Type()` (typeof, "null" for null), `.IsUndefined()`, `.IsNull()`, `.Truthy()`, `.Equal(w)`, `.InstanceOf(t)`. The zero `Value` is undefined.
- `jsi.NewFunc(func(this jsi.Value, args []jsi.Value) any) jsi.Func` (embeds `Value`; call `.Release()`); panics on a nil fn
- `jsi.UseFunc(c, fn) jsi.Func`: stable identity, calls the latest `fn`, released on unmount; panics on a nil fn
- `jsi.UseScript(c, src, opts ...jsi.ScriptOptions) (loaded bool, err error)`: one `<script>` per src per page, re-renders on load; failures are not cached. Empty, `javascript:`, `vbscript:` and `data:` URLs return an error.
- `jsi.ScriptOptions{Integrity, CrossOrigin string}`: SRI hash (`"sha384-..."`) for CDN scripts; `CrossOrigin` defaults to `"anonymous"` when `Integrity` is set. Shared per src, so the first caller's options shape the tag; a later caller asking for an `Integrity` the tag wasn't added with gets an error instead of `loaded`.
- `jsi.Await(promise) (jsi.Value, error)`, `jsi.Import(url) (jsi.Value, error)`: block, so call from your own goroutine; rejections are `*jsi.Error`. `Import` refuses the same URLs as `UseScript`. It uses `window.__pogoImport` from pogo's boot script, so a strict CSP (no `unsafe-eval`) works; elsewhere it falls back to `Function`, and a CSP failure comes back as an error.
- `jsi.Try(func()) error`: JS exceptions as `*jsi.Error` (`.Value` holds the thrown value)
- js/wasm builds only: `jsi.FromJS(js.Value)`, `v.JS() js.Value` for mixing with `syscall/js`

## `github.com/pavelgj/pogo/uitest`

- `uitest.Mount(node, opts...)` / `uitest.Hydrate(node, opts...)` -> `*Screen`. `uitest.HydrateHTML(ssrHTML, node, opts...)` hydrates against given markup (e.g. SSR rendered with different data) and `.HydrationMismatches()` lists the attributes hydration had to patch.
- `*Screen`: `.Update(node)`, `.Unmount()`, `.Flush()`, `.Text()`, `.HTML()`, `.ByTestID(id)`, `.QueryByTestID(id)`, `.AllByTestID(id)`, `.ByTag(tag)`, `.AllByTag(tag)`, `.ByText(substr)`, `.DispatchDocument(ui.Event{...})` (fires `UseDocumentEvent`/`UseHotkey` listeners; set `TargetEditable: true` to simulate typing in a field)
- `*Element`: the same queries scoped to its subtree (`row.ByTestID("delete")`), `.Tag()`, `.Namespace()`, `.Text()`, `.Attr(name)`, `.HasAttr(name)`, `.Value()`, `.Checked()`, `.IsFocused()`, `.Click()`, `.Input(val)` (fires `input`), `.Change(val)` (fires `change`, for `ui.OnChange` on selects), `.Check(bool)`, `.Submit()`, `.KeyDown(key)`, `.Dispatch(ui.Event{...})` (any event by `Type`, no bubbling)
- No layout engine: fake sizes with `el.SetLayout(uitest.Layout{ScrollHeight: 500, ClientHeight: 100, ClientWidth: 320})`; `el.Scroll(top)` simulates a user scroll (fires `scroll`), `el.ScrollTop()` reads what `DOMRef.SetScrollTop` set. `DOMRef.ShowModal`/`Close` toggle the dialog's `open` attribute (`el.HasAttr("open")`), and `Close` fires `close`. `uitest.WithAppleKeyboard()` makes `mod` mean Meta (default Ctrl).
- Fake clock for `UseInterval`, `UseTimeout` and `UseQuery` polling: `uitest.NewClock()`, `uitest.WithClock(clock)`, `clock.Advance(d)` (fires due timers in order, synchronously), `clock.Pending()`.
- Setters called from goroutines (an unmocked RPC finishing, your own `go func`) are serialized with Screen/Element calls, so tests are race-free under `-race`. Don't call Screen/Element methods from inside an event handler or effect; that deadlocks.

```go
clock := uitest.NewClock()
screen := uitest.Mount(ui.C(Counter, 0), uitest.WithClock(clock))
screen.ByTestID("auto").Click()
clock.Advance(3 * time.Second) // three ticks, no sleeping
screen.ByTestID("row-2").Dispatch(ui.Event{Type: "keydown", Key: "Enter", CtrlKey: true})
screen.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true}) // c.UseHotkey("mod+k", ...)
```
- SSR of `ui.TextArea(ui.Value(v))` and `ui.Select(ui.Value(v), ...)` renders the textarea content and the `selected` option, so hydrated screens see the same values.

## CLI Config (`pogo.json` & Environment Variables)

```json
{
  "server": "./cmd/server",
  "client": "./cmd/client",
  "public": "./public",
  "out": "./dist",
  "addr": "127.0.0.1:3000",
  "compiler": "go",
  "panic": "print",
  "embed": false,
  "maxWasmGzip": "250KB",
  "beforeBuild": ["tailwindcss -i styles/app.css -o public/styles.css --minify"],
  "devProcesses": ["tailwindcss -i styles/app.css -o public/styles.css --watch"]
}
```

`addr` is the `pogo dev` listen address (also `--addr`). It defaults to loopback, and a bare `:3000` binds loopback too; on loopback the dev server also rejects requests whose `Host` isn't `localhost`/`127.0.0.1`/`[::1]` (DNS rebinding). Use `0.0.0.0:3000` to test from another device. The production server ignores it and listens on `ServerConfig.Addr` (default `POGO_ADDR` or `:3000`, all interfaces), logging the address it bound.

`beforeBuild` runs shell commands (`sh -c`, `cmd /C` on Windows) in order from the project dir at the start of `pogo build`, before `public/` is hashed; any failure aborts the build. `devProcesses` are long-running commands started with `pogo dev` (output prefixed with the command name) and stopped with it, including child processes. Anything they write to watched files (`.css`, `.js`, `.html`, `.svg`, `.go`) triggers a reload; when only `.css` files changed, `pogo dev` re-fetches the page's same-origin stylesheets in place instead, keeping component state.

For the Tailwind example above, `styles/app.css` is `@import "tailwindcss"; @source "../shared";` and `ServerConfig.Stylesheets` lists `/public/styles.css`. The Play CDN alternative (no build step, prototyping only) is a `ui.Script(ui.Src("https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"))` in `ServerConfig.Document`; see `examples/tailwind`.

`panic` controls TinyGo prod builds. `"print"` (default) keeps `recover()` working, which `ui.ErrorBoundary` needs. `"trap"` aborts on any panic and saves about 30 KB brotli; only use it if you don't rely on ErrorBoundary.

`maxWasmGzip` fails `pogo build` when the gzipped client bundle exceeds the budget (gzip, not brotli, because pogo always produces it). The check runs before the server is linked and removes `dist/`, so a failed build never leaves a runnable `dist/server`. Pair it with `pogo check` in CI.

`embed` (or `pogo build --embed`) compiles manifest, WASM, and `public/` into the server binary, so `dist/` contains just `server`. Assets are staged in `<server pkg>/_pogo_embed/` during the build (gitignored) and the glue code is injected with `go build -overlay`; no generated files are left in the source tree.

Server asset resolution (prod): `ServerConfig.DistFS` > `DistDir` / `POGO_DIST_DIR` > embedded assets > `manifest.json` next to the executable. To embed manually, point `DistFS` at any `fs.FS` with the `dist/` layout:

```go
srv := app.NewServer(app.ServerConfig{DistFS: myAssets}) // manifest.json, _pogo/, public/
```

Server environment overrides: `POGO_ADDR`, `POGO_PUBLIC_DIR`, `POGO_DIST_DIR`, `POGO_DEV=1`.
