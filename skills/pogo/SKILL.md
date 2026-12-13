---
name: pogo
description: Build, test, and bundle full-stack Go web applications with the pogo framework (github.com/pavelgj/pogo), including SSR, WASM hydration, Go 1.27 generic hook methods, client-side routing, typed JSON RPCs, and pure-Go uitest component tests. Use when creating or modifying a pogo project, writing pogo UI components, routes, loaders, RPCs, or tests, or running pogo CLI commands (new, dev, build, test).
---

# pogo Framework Guide

`pogo` (`github.com/pavelgj/pogo`) is a 100% Go full-stack web framework requiring **Go 1.27+** (generic methods) and optionally **TinyGo 0.42+** for small production WASM bundles.

For the full list of element builders, attributes, events, router methods, `uitest` helpers, and config options, read `references/api.md` when needed.

## Project Layout

```text
my-app/
├── pogo.json            # CLI config (server, client, public, out, addr, compiler, embed, beforeBuild/devProcesses hooks)
├── shared/              # Shared by BOTH native server and WASM client (no net/http!)
│   ├── routes.go        # app.DefineRoute, rpc.Define, shared domain structs
│   ├── layout.go        # Shared Layout + optional NotFoundPage
│   └── *.go / *_test.go # Pages, components, and pure-Go uitest tests
├── cmd/server/main.go   # Native Go HTTP server: route loaders, RPC handlers, middleware
├── cmd/client/main.go   # //go:build js && wasm entrypoint: registers routes + Hydrate("#app")
└── public/              # Static assets served under /public/ (content-hashed in prod)
```

## CLI Workflow

If `pogo` is not on `PATH`, install it or invoke it with `go run`:

```bash
# Install globally (`pogo` binary in $GOPATH/bin):
go install github.com/pavelgj/pogo@latest

# Zero-install (or alias it for convenience):
go run github.com/pavelgj/pogo@latest <command>
alias pogo="go run github.com/pavelgj/pogo@latest"

# Or pin per-project (Go 1.24+ tool directive; `pogo new` sets this up):
go get -tool github.com/pavelgj/pogo
go tool pogo <command>
```

Every subcommand supports `-h`.

(Inside a local clone of the `pogo` repository itself, use `go run . <command>`; see `CONTRIBUTING.md`.)

Common commands (shown with `pogo`; substitute `go run github.com/pavelgj/pogo@latest` if not installed):

```bash
pogo new my-app                                    # Scaffold a starter project
pogo dev                                           # Live-reload dev server (Go WASM, ~0.4 s rebuilds; CSS-only edits hot-swap without reload)
                                                   # Binds 127.0.0.1:3000; --addr 0.0.0.0:3000 exposes it on the network
pogo test -v ./...                                 # Pure-Go unit, SSR, hydration, and mocked-RPC tests
pogo check                                         # Fail if the client (incl. third-party deps) imports heavy packages
pogo build --compiler tinygo --analyze             # Optimized prod build (TinyGo + wasm-opt + gzip/brotli)
./dist/server                                      # Run built production server (auto-detects dist/manifest.json)
pogo build --compiler tinygo --embed               # Single-file dist/server with all assets compiled in
```

Use `--compiler go` during development for fast rebuilds and `--compiler tinygo` for production bundles.

## Core Patterns

### 1. Define Shared Routes and Typed RPCs (`shared/routes.go`)

Keep `shared/` free of `net/http` and `encoding/json` so the WASM client stays small and TinyGo-compatible.

```go
package shared

import (
	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
)

type Todo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type TodosProps struct {
	Items []Todo `json:"items"`
}

var TodosRoute = app.DefineRoute("/todos", "Todos", TodosPage)

var TodoDetailRoute = app.DefineRoute("/todos/:id", "Todo", TodoDetailPage).
	WithHead(func(p TodoDetailProps) app.Head {
		return app.Head{Title: p.Item.Title, Description: "Todo #" + p.Item.ID}
	})

// One list for both sides: client.Register(Routes...) and ServerConfig.Routes.
var Routes = app.Routes(TodosRoute, TodoDetailRoute)

var CreateTodoRPC = rpc.Define[CreateTodoReq, Todo]("POST", "/api/todos")
```

### 2. Write Components with Go 1.27 Generic Hook Methods (`shared/*.go`)

```go
func Counter(c *ui.Ctx, initial int) ui.Node {
	count, setCount := c.UseState(initial)
	doubled := c.UseMemo(func() int { return count * 2 }, count)
	inputRef := c.UseDOMRef()

	c.UseEffect(func() func() {
		// Runs on mount and whenever count changes (browser only; skipped during SSR).
		return nil
	}, count)

	return ui.Div(ui.Class("card"),
		ui.H2(ui.Textf("Count: %d (2x: %d)", count, doubled)),
		ui.Input(ui.AttachRef(inputRef), ui.Placeholder("Note")),
		ui.Button(ui.OnClick(func() { setCount(count + 1) }), ui.Text("+1")),
	)
}
```

Use `rpc.UseMutation` inside pages to manage pending/error state; unmounting cancels calls in flight (`.Cancel()` does it on demand):

```go
create := rpc.UseMutation(c, CreateTodoRPC)
items, updateItems := c.UseStateFunc(props.Items)

addTodo := func() {
	create.Run(CreateTodoReq{Title: draft}, func(created Todo) {
		updateItems(func(prev []Todo) []Todo {
			return append(append([]Todo(nil), prev...), created)
		})
	})
}
```

Use `rpc.UseQuery` for reads that refetch when their input changes or poll, and keep list state like sort and filters in the URL with a shallow `Replace` (no loader run):

```go
func ProcessesPage(c *ui.Ctx, p ProcessesProps) ui.Node {
	router := app.UseRouter(c)
	sort := router.Query.Get("sort")
	// Initial is the loader's data (skips the first fetch); polling pauses in hidden tabs.
	procs := rpc.UseQuery(c, ProcessesRPC, ProcessFilter{Sort: sort},
		rpc.QueryOptions[ProcessList]{Initial: &p.Procs, Interval: 2 * time.Second})

	sortBy := func(s string) {
		router.Replace(router.Query.With("sort", s).String(), app.Shallow())
	}
	// render procs.Data, procs.Err, procs.Loading ...
}
```

Use `rpc.UseStream` when the server produces output incrementally (LLM tokens, progress). Define it with `rpc.DefineStream[Req, Chunk, Resp]`, register with `srv.HandleStream`, and append chunks with a functional update:

```go
text, updateText := c.UseStateFunc("")
chat := rpc.UseStream(c, ChatRPC)
chat.Run(ChatReq{Prompt: prompt}, func(ch ChatChunk) {
	updateText(func(prev string) string { return prev + ch.Text })
}, nil) // onDone(ChatResp) runs after the last chunk
```

Timers are hooks too: `c.UseInterval(d, fn)` (zero pauses) and `c.UseTimeout(d, fn, deps...)` (a debounce). Both call the latest `fn` and stop on unmount. So are global shortcuts: `c.UseHotkey("mod+k", func() { setPaletteOpen(true) })`.

### 3. Wire Server and WASM Client

Server (`cmd/server/main.go`):

```go
srv := app.NewServer(app.ServerConfig{
	Layout:       shared.Layout,
	Stylesheets:  []string{"/public/styles.css"},
	NotFoundView: shared.NotFoundPage,
	Routes:       shared.Routes, // startup panic if a listed route has no HandleRoute
})
srv.Use(myMiddleware)

srv.HandleRoute(shared.TodoDetailRoute, func(ctx context.Context, r *http.Request) (shared.TodoDetailProps, error) {
	item, ok := store.Get(app.Param(r, "id"))
	if !ok {
		return shared.TodoDetailProps{}, app.NotFound() // or app.Redirect("/login")
	}
	return shared.TodoDetailProps{Item: item}, nil
})

srv.HandleRPC(shared.CreateTodoRPC, func(ctx context.Context, req shared.CreateTodoReq) (shared.Todo, error) {
	if req.Title == "" {
		return shared.Todo{}, rpc.StatusError(http.StatusUnprocessableEntity, "title is required")
	}
	return store.Add(req.Title), nil
})

log.Fatal(srv.ListenAndServe())
```

Client (`cmd/client/main.go`, must have `//go:build js && wasm`):

```go
//go:build js && wasm

package main

import (
	"github.com/pavelgj/pogo/app"
	"my-app/shared"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.SetNotFoundView(shared.NotFoundPage)
	client.Register(shared.Routes...)
	client.Hydrate("#app") // blocks forever to service browser events
}
```

### 4. Auth, Sessions, and Shared App Data

Prefer `HttpOnly` session cookies for SSR apps (browsers send cookies automatically on document SSR loads, `/_pogo/data` navigations, and RPCs):

- Validate cookies or `Authorization` headers in `srv.Use(...)` middleware and attach the user to `r.Context()`. Client-side navigations reach middleware with the target page's URL (not `/_pogo/data`), so path-based guards cover them too.
- Set cookies/headers inside typed RPCs or loaders using `rpc.SetCookie(ctx, cookie)` / `app.SetCookie(ctx, cookie)` / `app.SetHeader(ctx, k, v)`.
- Share the signed-in user across `Layout` and all pages without repeating it in every route's props using `app.DefineAppData[Session]("session")` + `srv.HandleAppData` + `client.RegisterAppData` + `app.UseAppData(c, spec)`. Multiple named specs compose (e.g. `"session"` and `"flags"`).
- In uitest, `router.Navigate`/`Replace`/`Reload` are no-ops by default; wrap the component in `app.RouterContext.Provide(app.RouterState{Navigate: func(u string, _ ...app.NavOption) { ... }}, ...)` to assert on navigation after a mocked login.
- Post-login redirects: pass user-supplied targets (`?next=`) through `app.SafeRedirectPath(next, "/")` before `app.Redirect` or `router.Navigate`.
- CSRF: `srv.Handler()` rejects cross-site non-GET requests by default (`http.CrossOriginProtection`) and RPCs require `Content-Type: application/json`, so no token is needed for same-origin apps. When poking RPCs with curl, add `-H 'Content-Type: application/json'` to `-d` (415 otherwise); GET RPCs take the request as `?q=<url-encoded JSON>`.
- Error messages: outside `DevMode`, plain `errors.New(...)` from loaders and RPCs become a generic 500. Return `rpc.StatusError(422, "title is required")` / `app.StatusError(...)` for messages users should see.
- For Bearer tokens or CSRF headers from WASM, register `rpc.SetHeaderProvider(func() map[string]string { ... })` once in `cmd/client/main.go` (applies to both RPCs and `/_pogo/data` navigations).

### 5. Test Components and RPC Flows in Pure Go (`shared/*_test.go`)

```go
func TestTodosPage(t *testing.T) {
	rpc.Mock(t, CreateTodoRPC, func(_ context.Context, req CreateTodoReq) (Todo, error) {
		return Todo{ID: "99", Title: req.Title}, nil
	})

	screen := uitest.Hydrate(ui.C(TodosPage, TodosProps{}))
	screen.ByTestID("todo-input").Input("Ship it")
	screen.ByTag("form").Submit()

	if !strings.Contains(screen.Text(), "Ship it") {
		t.Fatalf("expected added todo, got %q", screen.Text())
	}
}
```

`rpc.Mock` (and `rpc.MockStream` for streams) runs mocked `rpc.UseMutation`, `rpc.UseQuery` and `rpc.UseStream` calls synchronously so tests stay deterministic without `time.Sleep`. For timers and polling, mount with a fake clock: `clock := uitest.NewClock(); screen := uitest.Mount(node, uitest.WithClock(clock)); clock.Advance(2 * time.Second)`. Queries also work on an element (`screen.ByTestID("row-3").ByTestID("delete")`), and `el.Dispatch(ui.Event{Type: "keydown", Key: "Enter", CtrlKey: true})` sends any event; `screen.DispatchDocument(ui.Event{Type: "keydown", Key: "k", CtrlKey: true})` reaches `UseHotkey`/`UseDocumentEvent`. There is no layout engine, so fake sizes with `el.SetLayout(uitest.Layout{...})` and scroll with `el.Scroll(top)`.

### 6. Call Third-Party JavaScript (`pogo/jsi`)

Use `pogo/jsi` instead of `syscall/js`: it compiles on the server too, so shared components need no build tags. Wrap each library in a component:

```go
func Sparkline(c *ui.Ctx, p SparklineProps) ui.Node {
	box := c.UseDOMRef()
	ready, loadErr := jsi.UseScript(c, "/public/vendor/sparkline.js")
	chart := c.UseRef(jsi.Value{})
	onPick := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		p.OnPick(args[0].Get("index").Int()) // latest props; stable identity; released on unmount
		return nil
	})

	c.UseEffect(func() func() { // create once the script is ready, destroy on unmount
		if !ready {
			return nil
		}
		chart.Current = jsi.Global().Get("Sparkline").New(jsi.Node(box), jsi.Obj{"data": p.Points, "onPick": onPick})
		return func() { chart.Current.Call("destroy"); chart.Current = jsi.Value{} }
	}, ready)

	c.UseEffect(func() func() { // push prop changes into the live instance
		if !chart.Current.IsUndefined() {
			chart.Current.Call("setData", p.Points)
		}
		return nil
	}, p.Points)

	if loadErr != nil {
		return ui.P(ui.Text(loadErr.Error()))
	}
	return ui.Div(ui.AttachRef(box)) // empty: the library owns its children
}
```

`jsi.Await(promise)` and `jsi.Import(url)` block, so run them in `go func() { ... }()` and report back with a state setter. Wrap calls that may throw in `jsi.Try(func() { ... })` to get a `*jsi.Error`.

For a fuller wrapper (typed config converted to `jsi.Obj`, a Go callback that returns a value to JS, mutating the live instance so it animates, re-creating on type/options change), see `examples/chartjs/chart/chart.go`. In native `uitest` the jsi hooks are inert (`UseScript` never reports loaded, the zero `jsi.Value` reports `IsUndefined()`), so test the Go side of such components without a browser.

## Guardrails and Common Pitfalls

- **Keep WASM imports lean**: Never import `encoding/json`, `net/http`, `net/url`, or `regexp` in `shared/` or `cmd/client/`. Use `pogo/wire`, which matches `encoding/json` output on both sides but uses a small pure-Go codec on WASM. Third-party packages used from `shared/` count too: `pogo dev`, `pogo build`, and `pogo check` print the import chain whenever the client reaches one of these, e.g. `cmd/client -> shared -> github.com/acme/validate -> regexp`. Fix by moving that dependency behind a server-only package or replacing it. Run `pogo build --compiler tinygo --analyze` to see per-package sizes.
- **Isolate stateful child components**: Mount child components with `ui.C(Child, props)` or `ui.C0(Child)` (not by calling `Child(c, props)` directly) so each instance gets its own hook state.
- **Stable hook order**: Call `c.UseState`, `c.UseMemo`, `c.UseEffect`, etc. unconditionally in the same order on every render, and only during render: a hook called from an effect, cleanup, handler or goroutine panics.
- **Hydration mismatches**: Hydration patches attributes that differ from the SSR markup, and `pogo dev` logs a console warning for each. Text and structure aren't patched, so keep the first client render equal to SSR (move client-only values like `time.Now()` or window size into an effect).
- **Avoid stale closures in async updates**: Prefer `c.UseStateFunc(initial)` over `c.UseState(initial)` when updating slices/structs from goroutines or RPC callbacks.
- **`UseEffect` default behavior**: `c.UseEffect(fn)` with no deps runs **once on mount** (cleanup on unmount). Pass deps `c.UseEffect(fn, a, b)` to re-run on change, or use `c.UseEffectAlways(fn)` for every render. Passing the same slice again is free (`c.UseMemo(sortRows, p.Rows, sort)` is fine for big tables); a slice rebuilt every render is deep-compared, so for large ones memoize the builder or pass a version counter.
- **Keyboard shortcuts**: `c.UseHotkey("mod+k", fn)` for app-wide shortcuts (`mod` is Cmd on macOS, Ctrl elsewhere; plain keys like `"/"` are skipped while typing in a field). `c.UseDocumentEvent(name, fn)` for other document listeners (outside clicks). `ui.OnKeyDownEvent` only sees keys while focus is inside the element.
- **Modals and measurement**: open `<dialog>` with `domRef.ShowModal()`/`.Close()` from an effect on `open`, plus `ui.On("close", ...)` to sync Escape back into state; the browser handles focus trap, backdrop and focus restore. `DOMRef` also has `ScrollTop`/`SetScrollTop`/`ScrollHeight`/`ClientHeight`/`ClientWidth` (0 until mounted, so read them in effects and handlers), e.g. to stick a log to the bottom or map pointer x to a chart index.
- **Local times and other browser-only output**: SSR formats `time.Local` in the server's zone, so the server HTML shows the wrong time until hydration patches it. Gate it on `c.UseHydrated()`: render a placeholder until it's true, then `t.Format("15:04")` uses the browser's zone (a fixed offset taken at startup, no DST changes, Go and TinyGo alike). The same applies to localStorage and window size; for attributes it also avoids hydration mismatch warnings.
- **Key dynamic lists**: `ui.Map(...)` returns a `ui.Node`, so pass it as a child (`ui.Ul(ui.Map(items, func(it Todo, _ int) ui.Node { return ui.Li(ui.Key(it.ID), ui.Text(it.Title)) }))`). Always attach `ui.Key(id)` (inside an element) or `ui.Keyed(id, node)` (around a component).
- **Register routes from one list**: Add new routes to `shared.Routes` (`app.Routes(...)`), which feeds both `client.Register(shared.Routes...)` and `ServerConfig.Routes`, then add the `srv.HandleRoute` (nil loader for prop-less pages). The server panics at startup if the list and the handlers disagree. If a route still reaches the browser unregistered, the client logs an error (and shows the dev overlay), keeps the SSR markup instead of hydrating, and falls back to a full page load on navigation.
- **SVG elements**: Use `ui.Svg`, `ui.Path`, `ui.Circle`, etc. (or `ui.ElNS(ui.SVGNamespace, tag, ...)`) so the browser uses `createElementNS`.
- **Wrap fallible subtrees**: Use `ui.ErrorBoundary(fallback, child)` so a component panic renders a fallback instead of terminating the WASM runtime. Don't set `"panic": "trap"` in `pogo.json` if you rely on this (trap disables `recover()` in TinyGo builds).
- **Custom `<head>` / `<html>` / `<body>`**: Use `ServerConfig.Document` (favicons, fonts, CDN scripts, `lang`) instead of trying to render those tags from `Layout`, which only controls the inside of `#app`. Always include `d.Head`, `d.App` and `d.Scripts`, and spread `d.HTMLAttrs` / `d.BodyAttrs` on `<html>` / `<body>`.
- **Theme, title and other document state from components**: `app.UseRootAttr(c, "data-theme", prefs.Theme)` (or `UseBodyAttr`) sets it in SSR and keeps it in sync on the client; the innermost mounted caller wins and `""` defers to the next one; with none left the Document's own value returns. Values replace the attribute (no class merging), so use `data-*` for page state (`app.UseBodyAttr(c, "data-modal", "open")`), not `class`. `app.UseTitle(c, t)` overrides the route title, `app.UseTitleTemplate(c, fn)` in Layout formats all titles. Don't poke `document.documentElement` through `jsi`.
- **Client-mutable app data**: after an RPC saves a preference, update the UI with `setPrefs := app.UseSetAppData(c, PrefsData); save.Run(next, setPrefs)` instead of `router.Reload()`. The server value wins on the next navigation, so the RPC must persist it (cookie, DB).
- **Streaming RPCs**: in `srv.HandleStream` handlers, stop when `send` returns an error (the client cancelled or left); set cookies and headers before the first `send`, since it commits the response. Errors before the first chunk keep their status; later ones arrive in-band. Don't fake streaming with polling or a `UseQuery` loop.
- **Static assets**: Link `/public/...` paths by their original names (served `no-cache`); list stylesheets in `ServerConfig.Stylesheets` so prod builds rewrite them to immutable hashed URLs.
- **Security defaults you may trip over**: page URLs with a trailing slash 308-redirect to the slash-less path; SSR pages are `Cache-Control: private, no-cache` and RPCs `no-store` unless the loader/handler calls `app.SetHeader` (do that only for responses that are the same for every user); `rpc.Define` requires an explicit method and GET RPCs must be read-only; `ui.Attr("srcdoc", ...)` panics, so use `ui.UnsafeAttr` only for trusted markup; `/public/` serves regular files only (directories and symlinks are 404, in dev too, since `pogo build` drops them).
- **Tailwind**: For production, run the Tailwind CLI from `pogo.json` (`beforeBuild` with `--minify`, `devProcesses` with `--watch`), output to `public/styles.css`, and list it in `Stylesheets`. For prototypes, add the Play CDN script via `ServerConfig.Document` (see `examples/tailwind`). Write class names as full literals in `ui.Class(...)` / `ui.IfItem(...)`; never build them by concatenation, which the CLI cannot detect.
- **JS interop**: Only touch `jsi` values in effects, event handlers and JS callbacks; `jsi` panics during SSR. Give libraries an empty element (no pogo children) via `jsi.Node(domRef)`. Never call `jsi.Await` / `jsi.Import` directly in a handler or effect (deadlock); start a goroutine. `jsi.ValueOf` converts primitives, slices and string-keyed maps (`jsi.Obj`), not structs; nil slices/maps become `[]`/`{}`. Funcs from `jsi.NewFunc` need `Release()`; prefer `jsi.UseFunc` in components. Pin CDN scripts to an exact version with an SRI hash: `jsi.UseScript(c, src, jsi.ScriptOptions{Integrity: "sha384-..."})`, and pass the same options everywhere that src is used (a mismatched hash returns an error).
- **Client API docs**: `app.Client` is WASM-only, so use `GOOS=js GOARCH=wasm go doc github.com/pavelgj/pogo/app.Client`.

## Verification Checklist

After implementing or modifying a pogo feature:

1. Run `go test -race ./...` to verify unit, SSR, hydration, and mocked-RPC tests.
2. Verify WASM compilation: `GOOS=js GOARCH=wasm go build ./cmd/client`.
3. Run `pogo check` (heavy client imports), and if TinyGo is installed, verify bundle health: `pogo build --compiler tinygo --analyze`.
