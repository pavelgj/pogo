# pogo e2e tests

Browser end-to-end tests for pogo. They build real apps with the `pogo` CLI (from this
checkout), run the server binaries, and drive them in headless Chrome via
[chromedp](https://github.com/chromedp/chromedp).

This is a separate Go module so the framework itself stays dependency-free. It points
at the parent checkout through a `replace` directive.

## Running

```bash
cd e2e
go test ./...                      # everything, for both Go and TinyGo builds
go test ./... -compilers=go        # faster loop: skip TinyGo builds
go test -run TestDev -v .          # one area
go test -short ./...               # only the tests that need no browser, server or build
```

Requirements: Go 1.27+ and Chrome or Chromium. TinyGo, `brotli` and `wasm-opt` are
optional locally; tests that need them are skipped or narrowed with a log line.

| Setting | Effect |
| --- | --- |
| `-compilers=go,tinygo` | WASM compilers to test (default both) |
| `CHROME_BIN` | Chrome binary to use instead of the default lookup |
| `E2E_REQUIRE_TINYGO=1` | Fail instead of skipping when TinyGo is missing (CI sets this) |
| `E2E_REQUIRE_NETWORK=1` | Fail instead of skipping when the CDN for the Chart.js test is unreachable |
| `CI` | Any value runs Chrome with `--no-sandbox` |

## Layout

| Path | What it covers |
| --- | --- |
| `harness/` | Building and starting apps, `pogo dev`, the browser `Page` helpers |
| `testapp/` | Fixture app exercising most framework features in one place |
| `app_test.go` | Prod build: assets and caching, document, state, local time (`UseHydrated`), forms, error boundaries, navigation (retry after an error, a newer navigation aborting a slow one), wire |
| `live_test.go` | Polled GET `UseQuery`, shallow query updates, `UseHotkey` (real key presses, skipped in text fields), native modal `<dialog>` (Escape, focus restore), stick-to-bottom scrolling, `ClientWidth`, pointer offsets, hydration attribute patching
| `head_test.go` | `UseRootAttr` theme on `<html>` (SSR from a cookie, nested preview override, restore on unmount), `UseBodyAttr` restoring the Document's own values after a direct load, client-mounted `<select>` value, `UseSetAppData` after a save RPC, `UseTitle` and `UseTitleTemplate` (route, override and error titles) | |
| `stream_test.go` | Streaming RPC via `UseStream`: chunks rendered incrementally from a WASM fetch reader, final result, 422 before the first chunk, in-band 409 after it, Stop aborting the server handler |
| `auth_test.go` | Cookie session via middleware, loader redirects, app data, client headers |
| `jsi_test.go` | JS interop: a wrapped global library, ES modules, JS exceptions as errors, SRI on shared script tags, Chart.js from a CDN |
| `examples_test.go` | Smoke tests for `examples/demo`, `examples/chartjs` and `examples/tailwind` |
| `cli_test.go` | `pogo new`, `check`, `build` failures, embed, public filtering, CLI hardening |
| `dev_test.go` | `pogo dev`: CSS hot swap that keeps WASM state, reloads, build error page, repeated full loads (bfcache), devProcesses |
| `security_test.go` | Server hardening (RPC, guards, headers) and client navigation sinks |

The testapp is also a compact sample of how the pieces fit together (routes, loaders,
RPCs, app data, middleware, a custom document, jsi wrappers), so keep it clean.

## Writing tests

```go
func TestSomething(t *testing.T) {
	harness.ForEachCompiler(t, func(t *testing.T, c harness.Compiler) {
		// Builds are cached per test binary, so starting the same app again is cheap.
		app := harness.Start(t, "testapp", harness.Build{Compiler: c, Embed: true})

		p := app.Open(t, "/boundary") // waits for hydration
		p.Click(`[data-testid="toggle-crash"]`)
		p.WaitTextContains(`[data-testid="eb-fallback"]`, "crashy widget exploded")
		// Any uncaught exception or console.error fails the test at cleanup,
		// unless allowed with p.AllowErrors("substring").
	})
}

func TestDevThing(t *testing.T) {
	dev := harness.Dev(t, harness.CopyApp(t, "testapp")) // edits never touch the repo
	p := dev.Open(t, "/")
	dev.WriteFile(t, "public/styles.css", "body { color: red; }")
	p.WaitEval(`getComputedStyle(document.body).color === "rgb(255, 0, 0)"`)
}
```

Notes:

- A `Page` is bound to the `t` that opened it. Open pages per subtest; app processes
  can be shared across subtests.
- Select elements with `data-testid` (the `tid` helper in `main_test.go`).
- Prefer `Wait*` helpers over sleeps. They poll until a timeout and report the last
  value seen.
- When a bug is found (by hand or by a QA run), add a regression here next to the
  closest existing area, ideally reproducing it through the testapp.
