# pogo + Tailwind (CDN)

A small pogo app styled with the [Tailwind Play CDN](https://tailwindcss.com/docs/installation/play-cdn). The script and a custom `@theme` block are added through `ServerConfig.Document` in [cmd/server/main.go](cmd/server/main.go); components in [shared/home.go](shared/home.go) use plain `ui.Class(...)` strings, with conditional classes via `ui.IfItem`.

```bash
# from the repo root
go run . dev --dir ./examples/tailwind
go test ./examples/tailwind/...
```

The CDN compiles styles in the browser, so it needs network access and is meant for prototyping. For production, switch to the Tailwind CLI with `beforeBuild` / `devProcesses` hooks (see "Styling with Tailwind" in the [main README](../../README.md#styling-with-tailwind)); the components don't need to change, since all class names are written out in full.
