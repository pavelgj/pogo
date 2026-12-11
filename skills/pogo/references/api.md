# pogo API Reference

## `github.com/pavelgj/pogo/ui`

### Core & Control Flow
- `ui.Empty() ui.Node`, `ui.Text(s)`, `ui.Textf(fmt, args...)`, `ui.Fragment(nodes...)`
- `ui.If(cond, node)`, `ui.When(cond, func() Node)`, `ui.IfItem(cond, item)`, `ui.Items(items...)`
- `ui.Map[T](slice, func(item T, idx int) Node)`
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
- `c.UseDOMRef()` -> `*ui.DOMRef` (`.Focus()`, `.Blur()`, `.ScrollIntoView()`, `.IsMounted()`, `.Node()`)
- `c.UseEffect(func() func(), deps...)` (empty deps = run once on mount)
- `c.UseEffectAlways(func() func())`
- `c.UseContext(ctx)` -> `T`

### Elements & Attributes
- HTML: `El(tag, items...)`, `Div`, `Span`, `P`, `H1`-`H4`, `A`, `Button`, `Input`, `TextArea`, `Label`, `Form`, `Ul`, `Ol`, `Li`, `Nav`, `Header`, `Main`, `Footer`, `Section`, `Article`, `Code`, `Pre`, `Strong`, `Em`, `Small`, `Hr`, `Br`, `Img`, `Table`, `Thead`, `Tbody`, `Tr`, `Th`, `Td`, `Select`, `Option`
- SVG (`SVGNamespace`): `ElNS(ns, tag, items...)`, `Svg`, `G`, `Path`, `Circle`, `Rect`, `Line`, `Polyline`, `Polygon` + `ViewBox`, `D`, `Fill`, `Stroke`, `StrokeWidth`, `StrokeLinecap`, `StrokeLinejoin`, `Width`, `Height`, `Cx`, `Cy`, `R`, `X`, `Y`, `Rx`, `Ry`
- Attributes & props: `Attr(k, v)`, `BoolAttr(k, on)`, `Class(names...)` (merges multiple calls), `ID`, `Href`, `Src`, `Alt`, `Type`, `Name`, `Placeholder`, `Title`, `Role`, `Style`, `Target`, `Rel`, `Data(k, v)`, `Aria(k, v)`, `Disabled`, `AutoFocus`, `Required`, `Selected`, `Value` (controlled), `Checked` (controlled), `UnsafeHTML(raw)`, `AttachRef(domRef)`

### Events
- `On(eventName, func(ui.Event))` (works for custom Web Component events too)
- `OnClick(func())`, `OnClickEvent(func(ui.Event))`, `OnInput(func(string))`, `OnChange(func(string))`, `OnCheck(func(bool))`, `OnSubmit(func())` (auto-calls `PreventDefault()`), `OnSubmitEvent(func(ui.Event))`, `OnKeyDown(func(string))`, `OnKeyUp(func(string))`, `OnFocus(func())`, `OnBlur(func())`, `OnMouseEnter(func())`, `OnMouseLeave(func())`
- `ui.Event` fields: `Type`, `Value`, `Checked`, `Key`, `Button`, `CtrlKey`, `MetaKey`, `ShiftKey`, `AltKey`; methods: `PreventDefault()`, `StopPropagation()`, `HasModifier()`

## `github.com/pavelgj/pogo/app`

- `app.DefineRoute(pattern, title, viewFn)` -> `RouteSpec[P]` (supports `:param` segments)
- `route.WithHead(func(P) app.Head)` (`Head{Title, Description, Meta}`)
- `app.Link(href, items...)` (passes through modifier clicks, non-left clicks, and external URLs)
- `app.UseRouter(c)` -> `RouterState{Path, RawQuery, Query, Params, Loading, Navigate, Replace, Reload}` + `.QueryParam(key)`
- `app.DefineAppData[T]()` -> `AppDataSpec[T]` (`.Provide(val, children...)`), `app.UseAppData(c, spec)`
- Loader helpers & errors: `app.Param(r, "id")`, `app.ResponseWriter(ctx)`, `app.SetCookie(ctx, cookie)`, `app.SetHeader(ctx, k, v)`, `app.Redirect(loc)`, `app.RedirectStatus(code, loc)`, `app.NotFound()`, `app.StatusError(code, msg)`
- Server: `app.NewServer(ServerConfig{Addr, Layout, Stylesheets, PublicDir, DistDir, DevMode, NotFoundView, ErrorView})`, `srv.Use(mw)`, `srv.HandleAppData(spec, loader)`, `srv.HandleRoute(route, loader)`, `srv.HandleRPC(ep, handler)`, `srv.Mux()`, `srv.Handler()`, `srv.ListenAndServe()`
- Client (`//go:build js && wasm`): `app.NewClient(layout)`, `client.SetNotFoundView(fn)`, `client.SetErrorView(fn)`, `client.RegisterAppData(spec)`, `client.Register(route)`, `client.Hydrate("#app")`

## `github.com/pavelgj/pogo/rpc` & `wire`

- `rpc.Define[Req, Resp](method, path)` -> `Endpoint[Req, Resp]`
- `ep.Call(ctx, req)` -> `(Resp, error)`
- `rpc.UseMutation(c, ep)` -> `*Mutation[Req, Resp]` (`.Pending`, `.Err`, `.Run(req, onSuccess)`)
- `rpc.StatusError(status, msg)` / `*rpc.HTTPError` (`Status`, `Message`)
- `rpc.ResponseWriter(ctx)`, `rpc.SetCookie(ctx, cookie)`, `rpc.SetHeader(ctx, k, v)`
- `rpc.SetHeaderProvider(func() map[string]string)` (attaches custom headers on both RPC and `/_pogo/data` calls)
- `rpc.Mock(t, ep, handler)` (pure-Go test mock; runs mocked `UseMutation` synchronously)
- `wire.Marshal(v)`, `wire.Unmarshal(data, &dst)`, `wire.RawMessage`

## `github.com/pavelgj/pogo/uitest`

- `uitest.Mount(node)` / `uitest.Hydrate(node)` -> `*Screen`
- `*Screen`: `.Update(node)`, `.Unmount()`, `.Flush()`, `.Text()`, `.HTML()`, `.ByTestID(id)`, `.QueryByTestID(id)`, `.ByTag(tag)`, `.AllByTag(tag)`, `.ByText(substr)`
- `*Element`: `.Tag()`, `.Namespace()`, `.Text()`, `.Attr(name)`, `.Value()`, `.Checked()`, `.IsFocused()`, `.Click()`, `.Input(val)`, `.Check(bool)`, `.Submit()`, `.KeyDown(key)`

## CLI Config (`pogo.json` & Environment Variables)

```json
{
  "server": "./cmd/server",
  "client": "./cmd/client",
  "public": "./public",
  "out": "./dist",
  "addr": ":3000",
  "compiler": "go"
}
```

Server environment overrides: `POGO_ADDR`, `POGO_PUBLIC_DIR`, `POGO_DIST_DIR`, `POGO_DEV=1`.
