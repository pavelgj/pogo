# goui

A 100% Go full-stack web framework proof of concept (React + Next.js + Vite ergonomics, zero Node/JS build tooling). Designed for Go 1.27+ generic methods.

## Packages

- `ui`: Typed VDOM builders, stateful function components, Go 1.27 generic hook methods (`c.UseState`, `c.UseStateFunc`, `c.UseMemo`, `c.UseRef`, `c.UseEffect`, `c.UseContext`), keyed fiber reconciler, SSR HTML renderer, and `js/wasm` browser DOM driver.
- `app`: Shared route specs (`app.DefineRoute`), SSR server with `/_goui/data` navigation loader endpoint, and WASM hydrator + History API client router (`app.Link`, `app.UseRouter`).
- `rpc`: Shared typed JSON RPC endpoints (`rpc.Define`, `srv.HandleRPC`, `ep.Call`). The WASM build calls browser `fetch` directly and avoids importing `net/http`.
- `uitest`: Pure-Go in-memory DOM driver + SSR HTML parser for fast component and hydration testing with `go test`.
- `cmd/goui`: Pure-Go CLI (`dev`, `build`, `test`) with file watching, SSE live reload, compile-error overlay, content-hashed assets, pre-compressed gzip WASM, and pluggable `--compiler=go|tinygo`.
- `examples/demo`: Multi-page SSR + WASM sample app (Counter, server-backed Todos, client-side routing, and pure-Go component tests).

## Quickstart

Run tests (no browser required):

```bash
go run ./cmd/goui test -v ./...
```

Start the dev server with live reload:

```bash
go run ./cmd/goui dev --dir ./examples/demo
# open http://localhost:3000
```

Build a production bundle and run it:

```bash
go run ./cmd/goui build --dir ./examples/demo
./examples/demo/dist/server
```

## TinyGo notes

Standard Go WASM (`--compiler=go`) builds fast and supports the full stdlib, producing a ~1.34 MB gzipped bundle for the demo app. For smaller bundles, `goui dev` and `goui build` accept `--compiler=tinygo` (requires TinyGo 0.42+ for Go 1.27 generic methods):

- Client `rpc` and `app` code uses browser `fetch` via `syscall/js` instead of `net/http`.
- Components can optionally be registered with `ui.Define` for reflection-free component identity.
