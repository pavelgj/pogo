# pogo

A 100% Go full-stack web framework (React + Next.js + Vite ergonomics, zero Node/JS build tooling). Designed for Go 1.27+ generic methods and TinyGo 0.42+ production WASM bundles.

```go
// shared/app.go: compiled into both the server and the WASM client.
type Post struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Likes int    `json:"likes"`
}

type LikeReq struct {
	ID string `json:"id"`
}

var (
	PostRoute = app.DefineRoute("/posts/:id", "Post", PostPage)
	LikeRPC   = rpc.Define[LikeReq, Post]("POST", "/api/like")
	Routes    = app.Routes(PostRoute)
)

func PostPage(c *ui.Ctx, p Post) ui.Node {
	post, setPost := c.UseState(p)
	like := rpc.UseMutation(c, LikeRPC)
	return ui.Article(
		ui.H1(ui.Text(post.Title)),
		ui.Button(
			ui.Disabled(like.Pending),
			ui.OnClick(func() { like.Run(LikeReq{ID: post.ID}, setPost) }),
			ui.Textf("Like (%d)", post.Likes),
		),
	)
}
```

```go
// cmd/server/main.go: SSR with typed loaders, then the client hydrates.
srv := app.NewServer(app.ServerConfig{Routes: shared.Routes})
srv.HandleRoute(shared.PostRoute, func(ctx context.Context, r *http.Request) (shared.Post, error) {
	return db.Get(app.Param(r, "id"))
})
srv.HandleRPC(shared.LikeRPC, func(ctx context.Context, req shared.LikeReq) (shared.Post, error) {
	return db.Like(req.ID)
})
log.Fatal(srv.ListenAndServe())

// cmd/client/main.go (//go:build js && wasm)
client := app.NewClient(nil) // optional shared layout
client.Register(shared.Routes...)
client.Hydrate("#app")
```

```go
// shared/app_test.go: plain `go test`, no browser.
func TestLike(t *testing.T) {
	rpc.Mock(t, LikeRPC, func(_ context.Context, req LikeReq) (Post, error) {
		return Post{ID: req.ID, Title: "Hello", Likes: 1}, nil
	})
	screen := uitest.Hydrate(ui.C(PostPage, Post{ID: "1", Title: "Hello"}))
	screen.ByTag("button").Click()
	screen.ByText("Like (1)") // panics if missing
}
```

## Agent Skill

Building with an AI coding agent? Install the [pogo skill](skills/pogo/SKILL.md):

```bash
npx skills add pavelgj/pogo
```

Or copy `skills/pogo/` into your agent's skills directory.

## When to use pogo (and when not to)

`pogo` is an experiment in how far a 100% Go full-stack framework can go with Go 1.27 generic methods and TinyGo. It is surprisingly competitive on bundle size (~145-175 KB brotli with TinyGo, depending on panic mode) and update speed, but it does not try to out-JS a mature JavaScript framework.

### Good fits

- **Internal tools, dashboards, and self-hosted admin UIs**: One language, one `go.mod`, zero `node_modules` or JS bundler churn. Fast SSR, pure-Go component tests (`go test -race ./...`), and simple deployment matter more than shaving 30 KB off cold mobile loads.
- **Web UIs bundled with Go CLIs or local dev tools**: If you already ship a Go binary that needs a local web console (observability UI, DB browser, dev dashboard), keeping the entire stack in one Go repo is much simpler than maintaining a separate Node/React frontend. `pogo build --embed` produces a single self-contained binary (WASM, CSS, and manifest compiled in), and `ServerConfig.DistFS` accepts any `fs.FS` if you embed assets yourself.
- **Client-side Go logic**: Apps that already have real Go code (validators, parsers, policy engines, local-first tools) that you want to run in the browser while sharing exact types across server loaders and RPCs. `pogo check` (also run by `dev` and `build`) flags when a shared dependency drags `regexp`, `encoding/json`, `net/http`, etc. into the browser bundle and prints the import chain responsible.

### Probably use something else if

- **You rely heavily on the JS component ecosystem**: Off-the-shelf rich text editors, data grids, charting libraries, and accessible UI kits (Radix, shadcn, Monaco, etc.) live in JS/TS. Wrapping them from WASM gets tedious quickly.
- **You are building a public, mobile-first consumer site**: Native JS frameworks still win on smallest cold-start payloads, bulk initial DOM creation (no WASM/JS bridge), and mature browser profiling/DevTools.
- **You want stateful HMR and frontend-first DX**: `pogo dev` rebuilds and restarts in ~0.4 s with standard Go, but Go changes do a full page reload rather than preserving component state like Vite Fast Refresh (only CSS edits hot-swap in place).
- **You only need light interactivity on top of Go SSR**: If you want 100% Go without a client-side VDOM runtime, Go + `templ` + HTMX/Datastar ships far less to the browser.

## Requirements

- **Go 1.27+** (required for generic methods like `c.UseState(...)` and `srv.HandleRoute(...)`)
- **TinyGo 0.42+** (optional, recommended for production WASM builds)
- **Binaryen `wasm-opt`** and **`brotli`** (optional, auto-detected by `pogo build`)

## Packages

- `ui`: Typed HTML & SVG VDOM builders, stateful components, Go 1.27 generic hook methods (`c.UseState`, `c.UseStateFunc`, `c.UseMemo`, `c.UseRef`, `c.UseDOMRef`, `c.UseEffect`, `c.UseHydrated`, `c.UseContext`, `c.UseInterval`, `c.UseTimeout`, `c.UseHotkey`, `c.UseDocumentEvent`), `DOMRef` actions and measurement (focus, scroll, size, native `<dialog>` modals), `ErrorBoundary`, `UnsafeHTML`, tag/attribute name validation and URL sanitizing (`javascript:` and friends are blocked; `ui.UnsafeAttr` for trusted values), LIS keyed reconciler, hydration that patches mismatched attributes (with dev warnings), SSR HTML renderer, and delegated `js/wasm` DOM host.
- `app`: Shared typed routes (`app.DefineRoute`, `.WithHead`) registered on both sides from one `app.Routes(...)` list (the server panics at startup on one-sided wiring), `:param` & query string routing, `app.Link`, `RouterState` (`Navigate`, `Replace`, `Reload`, typed `Query` builder, `app.Shallow()` query-only updates that skip the loader), named global app data for sessions/auth/flags (`app.DefineAppData`, `srv.HandleAppData`, `app.UseAppData`, client-side updates via `app.UseSetAppData`), document title and `<html>`/`<body>` attributes from components with SSR (`app.UseTitle`, `app.UseTitleTemplate`, `app.UseRootAttr`, `app.UseBodyAttr`), `app.Redirect` / `app.NotFound` / `app.SafeRedirectPath`, HTTP middleware (`srv.Use`), cookie/header helpers (`app.SetCookie`, `app.SetHeader`), custom 404/error views, a customizable HTML document (`ServerConfig.Document` for `<head>` tags, `<html>`/`<body>` attributes), SSR server (on-disk or embedded `fs.FS` assets) with secure defaults (canonical slash-less URLs, `private, no-cache` pages unless a loader opts into caching, `nosniff`, panic recovery), and WASM hydrator.
- `rpc`: Shared typed JSON RPC endpoints (`rpc.Define`, `srv.HandleRPC`, `rpc.StatusError`, `rpc.UseMutation`, `rpc.UseQuery` with polling and stale-response cancellation, streaming responses via `rpc.DefineStream` / `srv.HandleStream` / `rpc.UseStream`, `rpc.Mock`). Calls browser `fetch` directly on WASM without `net/http`. Handlers are hardened by default: explicit methods, JSON-only bodies with a size cap, cross-origin (CSRF) protection, `no-store` responses, and untyped errors masked outside dev mode.
- `wire`: JSON codec with `encoding/json` semantics everywhere. Native Go uses `encoding/json`; WASM uses a small pure-Go codec (byte-identical output, tested differentially) so TinyGo bundles never pull in `encoding/json`.
- `jsi`: Typed JavaScript interop for calling third-party libraries from components: `jsi.Value` calls, Go callbacks (`jsi.UseFunc`), script loading (`jsi.UseScript`), ES modules (`jsi.Import`), promises (`jsi.Await`) and JS exceptions as errors (`jsi.Try`). Builds on the server too, so shared components need no build tags.
- `uitest`: Pure-Go in-memory DOM driver + SSR HTML parser for fast component and hydration tests under `go test`, with scoped queries and a fake clock (`uitest.WithClock`) for timers and polling.
- `cmd/pogo`: Pure-Go CLI (`new`, `dev`, `build`, `test`, `check`) with file watching, SSE live reload with in-place CSS hot-swap (component state survives style edits), browser build-error overlay, content-hashed assets, pre-compressed gzip/brotli WASM, `--embed` single-binary builds, `beforeBuild` / `devProcesses` hooks for external tools (Tailwind, esbuild, codegen), heavy-import detection with import chains, a `maxWasmGzip` size budget, and `--analyze` TinyGo bundle profiling.

## Quickstart

Requires Go 1.27+. Install the CLI (or skip this and use `go run github.com/pavelgj/pogo@latest <command>`):

```bash
go install github.com/pavelgj/pogo@latest
```

```bash
pogo new my-app && cd my-app
pogo dev                                   # live reload at http://localhost:3000 (~0.4 s rebuilds, CSS hot-swaps)
                                           # loopback only; --addr 0.0.0.0:3000 to reach it from other devices
pogo test ./...                            # pure-Go component, SSR, hydration, and mocked-RPC tests
pogo check                                 # fail if the client bundle pulls in heavy packages

pogo build --compiler tinygo --analyze     # optimized prod build + per-package size breakdown
./dist/server

pogo build --compiler tinygo --embed       # or: one self-contained binary (WASM, CSS, manifest compiled in)
```

[`examples/demo`](examples/demo) is a fuller reference app (routing, loaders, RPC, app data, error views, JS interop, tests); [`examples/tailwind`](examples/tailwind) shows Tailwind via the CDN; [`examples/chartjs`](examples/chartjs) wraps Chart.js in a typed Go component. Working on pogo itself? See [CONTRIBUTING.md](CONTRIBUTING.md).

## Styling with Tailwind

Components set classes with `ui.Class(...)`, so Tailwind works as-is. Two setups:

**Tailwind CLI (production).** Install the [standalone binary](https://tailwindcss.com/blog/standalone-cli) (`brew install tailwindcss`, no Node needed) and let pogo run it:

```css
/* styles/app.css */
@import "tailwindcss";
@source "../shared";  /* scan Go components for class names */
```

```jsonc
// pogo.json
{
  "beforeBuild": ["tailwindcss -i styles/app.css -o public/styles.css --minify"],
  "devProcesses": ["tailwindcss -i styles/app.css -o public/styles.css --watch"]
}
```

```go
srv := app.NewServer(app.ServerConfig{Stylesheets: []string{"/public/styles.css"}, ...})
```

`pogo dev` keeps the watcher running. Edits to `styles/app.css` hot-swap the regenerated `public/styles.css` without a reload; new classes in `.go` files rebuild and reload as usual. `pogo build` regenerates and content-hashes it.

**Play CDN (prototyping).** No build step; add the script through `ServerConfig.Document`. It also styles classes added after hydration. Tailwind recommends it for development only, and it needs network access (vendor it into `public/` for offline or embedded tools).

```go
func document(c *ui.Ctx, d app.DocumentParts) ui.Node {
	return ui.Html(ui.Lang("en"),
		ui.Head(d.Head, ui.Script(ui.Src("https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"))),
		ui.Body(ui.Class("bg-slate-50 dark:bg-slate-950"), d.App, d.Scripts),
	)
}
```

Either way, write class names out in full (`ui.IfItem(active, ui.Class("ring-2 ring-sky-500"))`, not `"ring-" + color`): the CLI only finds literal strings in source.

## Using JavaScript libraries

`pogo/jsi` wraps `syscall/js` for calling third-party JS from shared components. Render an empty element, hand it to the library in an effect and pass Go callbacks with `jsi.UseFunc`:

```go
func Chart(c *ui.Ctx, p ChartProps) ui.Node {
	box := c.UseDOMRef()
	ready, _ := jsi.UseScript(c, "/public/vendor/chart.js") // one tag per page, re-renders on load
	onPick := jsi.UseFunc(c, func(_ jsi.Value, args []jsi.Value) any {
		p.OnPick(args[0].Get("index").Int()) // JS calls back into Go
		return nil
	})

	c.UseEffect(func() func() {
		if !ready {
			return nil
		}
		chart := jsi.Global().Get("Chart").New(jsi.Node(box), jsi.Obj{"data": p.Points, "onPick": onPick})
		return func() { chart.Call("destroy") }
	}, ready)

	return ui.Div(ui.AttachRef(box)) // empty: the library owns its children
}
```

Promise-based APIs and ES modules block until JS settles, so call them from a goroutine (blocking inside an event handler or effect deadlocks the WASM runtime):

```go
go func() {
	mod, err := jsi.Import("/public/vendor/format.mjs")
	if err != nil {
		setErr(err)
		return
	}
	s, err := jsi.Await(mod.Call("formatTotal", 1234.5, "EUR")) // rejections come back as *jsi.Error
	...
}()
```

Pin CDN scripts with Subresource Integrity so a compromised CDN can't swap the code. `UseScript` sets `crossorigin="anonymous"` when an integrity hash is given. Scripts are shared by URL, so if one caller pins a hash and the script was already added with a different (or no) hash, that caller gets an error instead of an unverified script:

```go
ready, err := jsi.UseScript(c, "https://cdn.jsdelivr.net/npm/chart.js@4.6.3/dist/chart.umd.min.js",
	jsi.ScriptOptions{Integrity: "sha384-15+MaZPOQzB6LgzespevqKOM2SRE6r5627BhWsFOtm0OQQS0adbw35Gsmt3mxPVE"})
```

`UseScript` and `Import` refuse empty, `javascript:`, `vbscript:` and `data:` URLs with an error. `jsi.ValueOf` (and every argument passed to JS) turns nil slices and maps into `[]` and `{}`, and stores a `"__proto__"` key as a plain property.

The package compiles on the server, where every call panics: effects and handlers never run during SSR, so a panic means interop code ended up in the render path. Without a DOM (SSR, native `uitest`, WASM tests under Node) the hooks stay inert (`UseScript` never reports loaded), so ready-gated effects never touch JS. See the Interop page in [`examples/demo`](examples/demo/shared/interop.go), and [`examples/chartjs`](examples/chartjs) for a complete wrapper around Chart.js from its CDN.

## Benchmarks (Apple M4 Pro, React 19.3.1 + Vite 6.4.6 vs pogo)

| Metric | React 19 + Vite | pogo (TinyGo 0.45) | pogo (Go 1.27) |
|---|---:|---:|---:|
| 3-page demo client bundle (Brotli, incl. `wasm_exec.js`) | 59.9 KB | ~175 KB (`panic: "print"`)<br>~145 KB (`panic: "trap"`) | ~778 KB |
| Warm dev 1-file rebuild (client + server rebuild and restart) | 0.66 s | 3.35 s | 0.42 s |
| SSR 100 items | 558 us | 106 us (Go server) | 106 us |
| Chrome: cold load to ready (localhost, br) | 7.4 ms | 10.9 ms | 14.9 ms |
| Chrome: create 1,000 rows | 18.7 ms | 57.9 ms | 70.8 ms |
| Chrome: update every 10th row (1,000) | 9.3 ms | 13.7 ms | 22.9 ms |
| Chrome: swap 2 rows (1,000, keyed) | 20.3 ms | 12.6 ms | 7.5 ms |
| Chrome: remove 1 row (from 1,000) | 17.6 ms | 18.2 ms | 15.6 ms |
| Chrome: 100 rapid counter clicks | 16.0 ms | 16.1 ms | 16.0 ms |

Chrome rows are medians of 3 passes x 5 runs. The React dev rebuild is Vite HMR, which only rebuilds the changed module; pogo rebuilds the WASM client and the server binary, then restarts the server. TinyGo prod builds default to `panic: "print"` so `ui.ErrorBoundary` can recover; `"trap"` is smaller but aborts on any panic.

## License

Apache License 2.0. See [LICENSE](LICENSE).
