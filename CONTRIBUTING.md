# Contributing to pogo

## Setup

Requires Go 1.27+. TinyGo 0.42+, Binaryen `wasm-opt`, `brotli`, and Node are optional but needed for production builds and WASM tests.

Inside this repo, run the CLI from source with `go run . <command>` instead of an installed `pogo`.

## Everyday commands

```bash
# Native tests (unit, component, SSR, hydration, mocked RPC, CLI)
go test -race ./...

# WASM tests for the packages that have js/wasm code paths
GOOS=js GOARCH=wasm go test -exec="$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./wire/... ./rpc/... ./uitest/... ./jsi/...

# Browser e2e tests (separate module, needs Chrome; see e2e/README.md)
(cd e2e && go test ./... -compilers=go)

# Lint
gofmt -l . && go vet ./...
GOOS=js GOARCH=wasm go vet ./examples/demo/cmd/client ./examples/tailwind/cmd/client ./examples/chartjs/cmd/client

# Demo app with live reload
go run . dev --dir ./examples/demo

# Production demo build (check bundle size and heavy imports)
go run . check --dir ./examples/demo
go run . build --dir ./examples/demo --compiler tinygo --analyze
./examples/demo/dist/server
```

## Guidelines

- **Keep the WASM client lean.** Code reachable from `cmd/client` (including `app`, `ui`, `rpc`, `wire` on js/wasm) must not import `encoding/json`, `net/http`, `net/url`, `regexp`, or `encoding/base64`. `go run . check --dir ./examples/demo` catches regressions.
- **Strong typing.** Prefer generics and typed specs over `any` and stringly-typed APIs.
- **New features ship with docs and samples.** Update, in the same change:
  - `README.md` (package overview, use cases, CLI line),
  - `skills/pogo/SKILL.md` and `skills/pogo/references/api.md` (agents read these),
  - `examples/demo` when the feature is user-facing, since it doubles as the reference app.
- **Tests.** Prefer pure-Go `uitest` tests for components and `httptest` for server behavior; add WASM tests when touching js/wasm-only code. Behavior that only shows up in a real browser or a real `pogo build`/`pogo dev` run (hydration, hot reload, interop, prod builds) belongs in `e2e/`, usually through `e2e/testapp`. Bugs found by QA runs land there as regressions.
- **Comments** should explain tradeoffs and non-obvious decisions, briefly.
