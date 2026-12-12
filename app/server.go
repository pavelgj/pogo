//go:build !(js && wasm)

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

// ServerConfig configures the full-stack SSR and API HTTP server.
type ServerConfig struct {
	Addr         string
	Layout       LayoutFunc
	Stylesheets  []string
	PublicDir    string
	DistDir      string
	DevMode      bool
	NotFoundView func(c *ui.Ctx, path string) ui.Node
	ErrorView    func(c *ui.Ctx, status int, msg string) ui.Node
}

type paramsCtxKey struct{}

// Param returns a matched URL parameter (e.g. ":id") inside a route loader.
func Param(r *http.Request, name string) string {
	params, _ := r.Context().Value(paramsCtxKey{}).(map[string]string)
	return params[name]
}

// ResponseWriter returns the active http.ResponseWriter inside a route loader or RPC handler.
func ResponseWriter(ctx context.Context) (http.ResponseWriter, bool) {
	return rpc.ResponseWriter(ctx)
}

// SetCookie writes a Set-Cookie header on the active HTTP response inside a route loader or RPC handler.
func SetCookie(ctx context.Context, c *http.Cookie) {
	rpc.SetCookie(ctx, c)
}

// SetHeader sets a response header on the active HTTP response inside a route loader or RPC handler.
func SetHeader(ctx context.Context, key, value string) {
	rpc.SetHeader(ctx, key, value)
}

type serverAppData struct {
	name string
	load func(ctx context.Context, r *http.Request) (raw wire.RawMessage, wrap func(ui.Node) ui.Node, err error)
}

type serverRoute struct {
	pattern string
	title   string
	load    func(ctx context.Context, r *http.Request) (propsJSON wire.RawMessage, head Head, node ui.Node, err error)
}

// Server serves SSR HTML pages, /_pogo/data navigation payloads, typed RPC endpoints,
// and static/WASM assets.
type Server struct {
	cfg         ServerConfig
	mux         *http.ServeMux
	middlewares []func(http.Handler) http.Handler
	routes      []serverRoute
	appData     []serverAppData
	manifest    Manifest
}

// NewServer creates a Server with sensible defaults read from POGO_* environment variables.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Addr == "" {
		cfg.Addr = envOr("POGO_ADDR", ":3000")
	}
	if cfg.PublicDir == "" {
		cfg.PublicDir = envOr("POGO_PUBLIC_DIR", "./public")
	}
	if cfg.DistDir == "" {
		cfg.DistDir = os.Getenv("POGO_DIST_DIR")
	}
	if !cfg.DevMode {
		cfg.DevMode = os.Getenv("POGO_DEV") == "1"
	}
	if !cfg.DevMode && cfg.DistDir == "" {
		if exe, err := os.Executable(); err == nil {
			exeDir := filepath.Dir(exe)
			if _, err := os.Stat(filepath.Join(exeDir, "manifest.json")); err == nil {
				cfg.DistDir = exeDir
			}
		}
	}

	s := &Server{
		cfg: cfg,
		mux: http.NewServeMux(),
		manifest: Manifest{
			WasmPath:     "/_pogo/app.wasm",
			WasmExecPath: "/_pogo/wasm_exec.js",
		},
	}

	if !cfg.DevMode && cfg.DistDir != "" {
		if raw, err := os.ReadFile(filepath.Join(cfg.DistDir, "manifest.json")); err == nil {
			_ = json.Unmarshal(raw, &s.manifest)
		}
	}

	s.mux.HandleFunc("GET /_pogo/data", s.handleRouteData)
	if !cfg.DevMode && cfg.DistDir != "" {
		s.mux.HandleFunc("GET /_pogo/", s.handleDistAsset)
	}
	s.mux.Handle("/public/", s.publicHandler())
	s.mux.HandleFunc("/", s.handlePage)

	return s
}

// Use appends HTTP middleware around the server handler (applied in registration order).
func (s *Server) Use(mw func(http.Handler) http.Handler) {
	if mw != nil {
		s.middlewares = append(s.middlewares, mw)
	}
}

// Mux returns the underlying ServeMux for custom HTTP routes.
func (s *Server) Mux() *http.ServeMux { return s.mux }

// Handler returns the server's root http.Handler with all registered middleware applied.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	for i := len(s.middlewares) - 1; i >= 0; i-- {
		h = s.middlewares[i](h)
	}
	return h
}

// HandleRoute registers an SSR page route and its typed server loader.
func (s *Server) HandleRoute[P any](route RouteSpec[P], load func(context.Context, *http.Request) (P, error)) {
	s.routes = append(s.routes, serverRoute{
		pattern: route.Pattern,
		title:   route.Title,
		load: func(ctx context.Context, r *http.Request) (wire.RawMessage, Head, ui.Node, error) {
			var props P
			if load != nil {
				var err error
				props, err = load(ctx, r)
				if err != nil {
					return nil, Head{}, ui.Empty(), err
				}
			}
			head := Head{Title: route.Title}
			if route.HeadFn != nil {
				h := route.HeadFn(props)
				if h.Title == "" {
					h.Title = route.Title
				}
				head = h
			}
			raw, err := json.Marshal(props)
			if err != nil {
				return nil, Head{}, ui.Empty(), fmt.Errorf("marshal route props: %w", err)
			}
			return raw, head, ui.C(route.View, props), nil
		},
	})
}

// HandleAppData registers a global server loader whose typed value is provided to
// Layout and all pages via app.UseAppData on every SSR load and client navigation.
// Several specs can be registered; loaders run in registration order and the first
// error (including app.Redirect) short-circuits the request.
func (s *Server) HandleAppData[T any](spec AppDataSpec[T], load func(context.Context, *http.Request) (T, error)) {
	for _, d := range s.appData {
		if d.name == spec.name {
			panic("pogo: HandleAppData called twice for app data " + spec.name)
		}
	}
	s.appData = append(s.appData, serverAppData{name: spec.name, load: func(ctx context.Context, r *http.Request) (wire.RawMessage, func(ui.Node) ui.Node, error) {
		var val T
		if load != nil {
			var err error
			val, err = load(ctx, r)
			if err != nil {
				return nil, nil, err
			}
		}
		raw, err := json.Marshal(val)
		if err != nil {
			return nil, nil, fmt.Errorf("marshal app data %q: %w", spec.name, err)
		}
		wrap := func(child ui.Node) ui.Node {
			return spec.Provide(val, child)
		}
		return raw, wrap, nil
	}})
}

// loadAppData runs every registered app data loader. wrap provides all values to a subtree
// and is nil when no app data is registered.
func (s *Server) loadAppData(ctx context.Context, r *http.Request) (map[string]wire.RawMessage, func(ui.Node) ui.Node, error) {
	if len(s.appData) == 0 {
		return nil, nil, nil
	}
	raws := make(map[string]wire.RawMessage, len(s.appData))
	wraps := make([]func(ui.Node) ui.Node, 0, len(s.appData))
	for _, d := range s.appData {
		raw, wrap, err := d.load(ctx, r)
		if err != nil {
			return nil, nil, err
		}
		raws[d.name] = raw
		wraps = append(wraps, wrap)
	}
	return raws, func(child ui.Node) ui.Node {
		for i := len(wraps) - 1; i >= 0; i-- {
			child = wraps[i](child)
		}
		return child
	}, nil
}

// HandleRPC registers a typed JSON RPC endpoint on the server.
func (s *Server) HandleRPC[Req, Resp any](ep rpc.Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error)) {
	rpc.Handle(s.mux, ep, fn)
}

// ListenAndServe starts the HTTP server on ServerConfig.Addr.
func (s *Server) ListenAndServe() error {
	log.Printf("pogo server listening on %s (dev=%v)", s.cfg.Addr, s.cfg.DevMode)
	return http.ListenAndServe(s.cfg.Addr, s.Handler())
}

func (s *Server) match(path string) (*serverRoute, map[string]string) {
	for i := range s.routes {
		if params, ok := MatchPattern(s.routes[i].pattern, path); ok {
			return &s.routes[i], params
		}
	}
	return nil, nil
}

func (s *Server) handleRouteData(w http.ResponseWriter, r *http.Request) {
	rawTarget := r.URL.Query().Get("path")
	targetPath, rawQuery := SplitURL(rawTarget)
	route, params := s.match(targetPath)

	// Clone request with target path + query so loaders read r.URL.Query() identically
	// during both initial SSR and client-side navigation.
	reqCtx := rpc.WithResponseWriter(context.WithValue(r.Context(), paramsCtxKey{}, params), w)
	reqCopy := r.Clone(reqCtx)
	reqCopy.URL.Path = targetPath
	reqCopy.URL.RawQuery = rawQuery

	appDataJSON, _, err := s.loadAppData(reqCopy.Context(), reqCopy)
	if err != nil {
		s.writeDataError(w, targetPath, rawQuery, nil, err)
		return
	}
	if route == nil {
		s.writeDataError(w, targetPath, rawQuery, appDataJSON, NotFound())
		return
	}

	rawProps, head, _, err := route.load(reqCopy.Context(), reqCopy)
	if err != nil {
		s.writeDataError(w, targetPath, rawQuery, appDataJSON, err)
		return
	}

	payload := PageData{
		Path:     targetPath,
		RawQuery: rawQuery,
		Title:    head.Title,
		Head:     head,
		Params:   params,
		Props:    rawProps,
		AppData:  appDataJSON,
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(payload)
}

// writeDataError answers a failed /_pogo/data load with a JSON PageData (and the error
// status code) so the client can render its error view with fresh app data.
func (s *Server) writeDataError(w http.ResponseWriter, path, rawQuery string, appData map[string]wire.RawMessage, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	var redir *RedirectError
	if errors.As(err, &redir) {
		_ = json.NewEncoder(w).Encode(PageData{Redirect: redir.Location})
		return
	}
	status, msg := http.StatusInternalServerError, err.Error()
	var routeErr *RouteError
	if errors.As(err, &routeErr) {
		status, msg = routeErr.Status, routeErr.Error()
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(PageData{Path: path, RawQuery: rawQuery, AppData: appData, Status: status, Error: msg})
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	targetPath := cleanPath(r.URL.Path)
	rawQuery := r.URL.RawQuery
	route, params := s.match(targetPath)
	reqCtx := rpc.WithResponseWriter(context.WithValue(r.Context(), paramsCtxKey{}, params), w)
	reqWithCtx := r.WithContext(reqCtx)

	appDataJSON, wrapAppData, err := s.loadAppData(reqCtx, reqWithCtx)
	if err != nil {
		s.handlePageError(w, r, targetPath, rawQuery, nil, nil, err)
		return
	}

	if route == nil {
		s.renderErrorPage(w, http.StatusNotFound, targetPath, rawQuery, "Page not found", appDataJSON, wrapAppData)
		return
	}

	rawProps, head, pageNode, err := route.load(reqCtx, reqWithCtx)
	if err != nil {
		s.handlePageError(w, r, targetPath, rawQuery, appDataJSON, wrapAppData, err)
		return
	}

	keyedPage := ui.Keyed(targetPath, pageNode)
	rootContent := keyedPage
	if s.cfg.Layout != nil {
		rootContent = ui.C(s.cfg.Layout, keyedPage)
	}
	if wrapAppData != nil {
		rootContent = wrapAppData(rootContent)
	}
	tree := RouterContext.Provide(RouterState{
		Path:     targetPath,
		RawQuery: rawQuery,
		Query:    ParseQuery(rawQuery),
		Params:   params,
	}, rootContent)

	ssrHTML := ui.RenderToString(tree)

	pageData := PageData{
		Path:     targetPath,
		RawQuery: rawQuery,
		Title:    head.Title,
		Head:     head,
		Params:   params,
		Props:    rawProps,
		AppData:  appDataJSON,
	}
	dataJSON, err := json.Marshal(pageData)
	if err != nil {
		http.Error(w, "marshal page data: "+err.Error(), http.StatusInternalServerError)
		return
	}
	safeJSON := strings.ReplaceAll(string(dataJSON), "</", `<\/`)

	doc := s.renderDocument(head, ssrHTML, safeJSON)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(doc)
}

func (s *Server) handlePageError(w http.ResponseWriter, r *http.Request, targetPath, rawQuery string, appDataJSON map[string]wire.RawMessage, wrapAppData func(ui.Node) ui.Node, err error) {
	var redir *RedirectError
	if errors.As(err, &redir) {
		code := redir.Code
		if code < 300 || code >= 400 {
			code = http.StatusFound
		}
		http.Redirect(w, r, redir.Location, code)
		return
	}
	var routeErr *RouteError
	if errors.As(err, &routeErr) {
		s.renderErrorPage(w, routeErr.Status, targetPath, rawQuery, routeErr.Error(), appDataJSON, wrapAppData)
		return
	}
	s.renderErrorPage(w, http.StatusInternalServerError, targetPath, rawQuery, err.Error(), appDataJSON, wrapAppData)
}

func (s *Server) renderErrorPage(w http.ResponseWriter, status int, path, rawQuery, msg string, appDataJSON map[string]wire.RawMessage, wrapAppData func(ui.Node) ui.Node) {
	var pageNode ui.Node
	if status == http.StatusNotFound && s.cfg.NotFoundView != nil {
		pageNode = ui.C(s.cfg.NotFoundView, path)
	} else if s.cfg.ErrorView != nil {
		type errProps struct {
			status int
			msg    string
		}
		pageNode = ui.C(func(c *ui.Ctx, p errProps) ui.Node {
			return s.cfg.ErrorView(c, p.status, p.msg)
		}, errProps{status: status, msg: msg})
	} else {
		pageNode = ui.Div(ui.Class("stack"),
			ui.H1(ui.Textf("%d", status)),
			ui.P(ui.Text(msg)),
		)
	}

	rootContent := pageNode
	if s.cfg.Layout != nil {
		rootContent = ui.C(s.cfg.Layout, pageNode)
	}
	if wrapAppData != nil {
		rootContent = wrapAppData(rootContent)
	}
	tree := RouterContext.Provide(RouterState{
		Path:     path,
		RawQuery: rawQuery,
		Query:    ParseQuery(rawQuery),
	}, rootContent)

	head := Head{Title: fmt.Sprintf("%d - %s", status, http.StatusText(status))}
	pageData := PageData{Path: path, RawQuery: rawQuery, Title: head.Title, Head: head, AppData: appDataJSON}
	dataJSON, _ := json.Marshal(pageData)
	safeJSON := strings.ReplaceAll(string(dataJSON), "</", `<\/`)

	doc := s.renderDocument(head, ui.RenderToString(tree), safeJSON)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(doc)
}

func (s *Server) renderDocument(head Head, ssrHTML, safeJSON string) []byte {
	var buf bytes.Buffer
	buf.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n")
	buf.WriteString("  <meta charset=\"utf-8\">\n")
	buf.WriteString("  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	buf.WriteString("  <title>" + html.EscapeString(head.Title) + "</title>\n")
	for _, t := range head.metaTags() {
		buf.WriteString(`  <meta ` + t.Attr + `="` + html.EscapeString(t.Key) + `" content="` + html.EscapeString(t.Content) + `" ` + headMetaAttr + `>` + "\n")
	}
	for _, css := range s.cfg.Stylesheets {
		resolved := css
		if mapped, ok := s.manifest.AssetMap[css]; ok {
			resolved = mapped
		}
		buf.WriteString(`  <link rel="stylesheet" href="` + html.EscapeString(resolved) + `">` + "\n")
	}
	buf.WriteString("</head>\n<body>\n")
	buf.WriteString(`<div id="app">`)
	buf.WriteString(ssrHTML)
	buf.WriteString("</div>\n")
	buf.WriteString(`<script id="__POGO_DATA__" type="application/json">`)
	buf.WriteString(safeJSON)
	buf.WriteString("</script>\n")
	buf.WriteString(`<script src="` + html.EscapeString(s.manifest.WasmExecPath) + `"></script>` + "\n")
	buf.WriteString(`<script>
(function() {
  const go = new Go();
  const wasmURL = ` + fmt.Sprintf("%q", s.manifest.WasmPath) + `;
  const boot = WebAssembly.instantiateStreaming
    ? WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject)
        .catch(() => fetch(wasmURL).then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject)))
    : fetch(wasmURL).then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject));
  boot.then(res => go.run(res.instance)).catch(err => console.error("pogo wasm boot failed:", err));
})();
</script>
`)
	if s.cfg.DevMode {
		buf.WriteString(devLiveReloadScript)
	}
	buf.WriteString("</body>\n</html>\n")
	return buf.Bytes()
}

// publicHandler serves /public/*. Production builds ship each file twice: the
// content-hashed copy (from manifest.AssetMap, cached forever) and the original
// name (for URLs hardcoded in components or CSS, revalidated on each use).
func (s *Server) publicHandler() http.Handler {
	dir := s.cfg.PublicDir
	if !s.cfg.DevMode && s.cfg.DistDir != "" {
		distPub := filepath.Join(s.cfg.DistDir, "public")
		if info, err := os.Stat(distPub); err == nil && info.IsDir() {
			dir = distPub
		}
	}
	files := http.StripPrefix("/public/", http.FileServer(http.Dir(dir)))
	hashed := make(map[string]bool, len(s.manifest.AssetMap))
	for _, h := range s.manifest.AssetMap {
		hashed[h] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hashed[r.URL.Path] {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func (s *Server) handleDistAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/_pogo/")
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	fullPath := filepath.Join(s.cfg.DistDir, "_pogo", name)
	if strings.HasSuffix(name, ".wasm") {
		w.Header().Set("Content-Type", "application/wasm")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Vary", "Accept-Encoding")
		accept := r.Header.Get("Accept-Encoding")
		if strings.Contains(accept, "br") {
			brPath := fullPath + ".br"
			if _, err := os.Stat(brPath); err == nil {
				w.Header().Set("Content-Encoding", "br")
				http.ServeFile(w, r, brPath)
				return
			}
		}
		if strings.Contains(accept, "gzip") {
			gzPath := fullPath + ".gz"
			if _, err := os.Stat(gzPath); err == nil {
				w.Header().Set("Content-Encoding", "gzip")
				http.ServeFile(w, r, gzPath)
				return
			}
		}
	} else if strings.HasSuffix(name, ".js") {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	http.ServeFile(w, r, fullPath)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

const devLiveReloadScript = `<script>
(function() {
  const es = new EventSource("/_pogo/events");
  let overlay = null;
  function showError(msg) {
    if (!overlay) {
      overlay = document.createElement("pre");
      overlay.id = "__pogo_err_overlay";
      overlay.style.cssText = "position:fixed;inset:0;margin:0;padding:24px;background:rgba(15,17,21,0.96);color:#f87171;font:14px/1.5 ui-monospace,SFMono-Regular,monospace;overflow:auto;z-index:99999;white-space:pre-wrap;";
      document.body.appendChild(overlay);
    }
    overlay.textContent = "pogo build error:\n\n" + msg;
  }
  es.addEventListener("reload", function() {
    window.location.reload();
  });
  es.addEventListener("build_error", function(e) {
    showError(e.data);
  });
})();
</script>
`
