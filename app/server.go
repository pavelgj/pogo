//go:build !(js && wasm)

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"goui/rpc"
	"goui/ui"
	"goui/wire"
)

// ServerConfig configures the full-stack SSR and API HTTP server.
type ServerConfig struct {
	Addr        string
	Layout      LayoutFunc
	Stylesheets []string
	PublicDir   string
	DistDir     string
	DevMode     bool
}

type paramsCtxKey struct{}

// Param returns a matched URL parameter (e.g. ":id") inside a route loader.
func Param(r *http.Request, name string) string {
	params, _ := r.Context().Value(paramsCtxKey{}).(map[string]string)
	return params[name]
}

type serverRoute struct {
	pattern string
	title   string
	load    func(ctx context.Context, r *http.Request) (propsJSON wire.RawMessage, node ui.Node, err error)
}

// Server serves SSR HTML pages, /_goui/data navigation payloads, typed RPC endpoints,
// and static/WASM assets.
type Server struct {
	cfg      ServerConfig
	mux      *http.ServeMux
	routes   []serverRoute
	manifest Manifest
}

// NewServer creates a Server with sensible defaults read from GOUI_* environment variables.
func NewServer(cfg ServerConfig) *Server {
	if cfg.Addr == "" {
		cfg.Addr = envOr("GOUI_ADDR", ":3000")
	}
	if cfg.PublicDir == "" {
		cfg.PublicDir = envOr("GOUI_PUBLIC_DIR", "./public")
	}
	if cfg.DistDir == "" {
		cfg.DistDir = os.Getenv("GOUI_DIST_DIR")
	}
	if !cfg.DevMode {
		cfg.DevMode = os.Getenv("GOUI_DEV") == "1"
	}
	// Auto-detect dist dir next to the built server binary (e.g. running ./dist/server directly).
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
			WasmPath:     "/_goui/app.wasm",
			WasmExecPath: "/_goui/wasm_exec.js",
		},
	}

	// Load production asset manifest when running a built bundle.
	if !cfg.DevMode && cfg.DistDir != "" {
		if raw, err := os.ReadFile(filepath.Join(cfg.DistDir, "manifest.json")); err == nil {
			_ = json.Unmarshal(raw, &s.manifest)
		}
	}

	s.mux.HandleFunc("GET /_goui/data", s.handleRouteData)
	if !cfg.DevMode && cfg.DistDir != "" {
		s.mux.HandleFunc("GET /_goui/", s.handleDistAsset)
	}
	s.mux.Handle("/public/", s.publicHandler())
	s.mux.HandleFunc("/", s.handlePage)

	return s
}

// Mux returns the underlying ServeMux for custom HTTP routes or middleware.
func (s *Server) Mux() *http.ServeMux { return s.mux }

// Handler returns the server's root http.Handler (useful with httptest.NewServer).
func (s *Server) Handler() http.Handler { return s.mux }

// HandleRoute registers an SSR page route and its typed server loader.
func (s *Server) HandleRoute[P any](route RouteSpec[P], load func(context.Context, *http.Request) (P, error)) {
	s.routes = append(s.routes, serverRoute{
		pattern: route.Pattern,
		title:   route.Title,
		load: func(ctx context.Context, r *http.Request) (wire.RawMessage, ui.Node, error) {
			var props P
			if load != nil {
				var err error
				props, err = load(ctx, r)
				if err != nil {
					return nil, ui.Empty(), err
				}
			}
			raw, err := json.Marshal(props)
			if err != nil {
				return nil, ui.Empty(), fmt.Errorf("marshal route props: %w", err)
			}
			return raw, ui.C(route.View, props), nil
		},
	})
}

// HandleRPC registers a typed JSON RPC endpoint on the server.
func (s *Server) HandleRPC[Req, Resp any](ep rpc.Endpoint[Req, Resp], fn func(context.Context, Req) (Resp, error)) {
	rpc.Handle(s.mux, ep, fn)
}

// ListenAndServe starts the HTTP server on ServerConfig.Addr.
func (s *Server) ListenAndServe() error {
	log.Printf("goui server listening on %s (dev=%v)", s.cfg.Addr, s.cfg.DevMode)
	return http.ListenAndServe(s.cfg.Addr, s.mux)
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
	targetPath := cleanPath(r.URL.Query().Get("path"))
	route, params := s.match(targetPath)
	if route == nil {
		http.Error(w, "route not found", http.StatusNotFound)
		return
	}
	reqCtx := context.WithValue(r.Context(), paramsCtxKey{}, params)
	rawProps, _, err := route.load(reqCtx, r.WithContext(reqCtx))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	payload := PageData{
		Path:   targetPath,
		Title:  route.title,
		Params: params,
		Props:  rawProps,
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	targetPath := cleanPath(r.URL.Path)
	route, params := s.match(targetPath)
	if route == nil {
		http.NotFound(w, r)
		return
	}

	reqCtx := context.WithValue(r.Context(), paramsCtxKey{}, params)
	rawProps, pageNode, err := route.load(reqCtx, r.WithContext(reqCtx))
	if err != nil {
		http.Error(w, "loader error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	keyedPage := ui.Keyed(targetPath, pageNode)
	rootContent := keyedPage
	if s.cfg.Layout != nil {
		rootContent = ui.C(s.cfg.Layout, keyedPage)
	}
	tree := RouterContext.Provide(RouterState{
		Path:   targetPath,
		Params: params,
	}, rootContent)

	ssrHTML := ui.RenderToString(tree)

	pageData := PageData{
		Path:   targetPath,
		Title:  route.title,
		Params: params,
		Props:  rawProps,
	}
	dataJSON, err := json.Marshal(pageData)
	if err != nil {
		http.Error(w, "marshal page data: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// Prevent embedded JSON from closing the <script> tag prematurely.
	safeJSON := strings.ReplaceAll(string(dataJSON), "</", `<\/`)

	doc := s.renderDocument(route.title, ssrHTML, safeJSON)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(doc)
}

func (s *Server) renderDocument(title, ssrHTML, safeJSON string) []byte {
	var buf bytes.Buffer
	buf.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n")
	buf.WriteString("  <meta charset=\"utf-8\">\n")
	buf.WriteString("  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	buf.WriteString("  <title>" + html.EscapeString(title) + "</title>\n")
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
	buf.WriteString(`<script id="__GOUI_DATA__" type="application/json">`)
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
  boot.then(res => go.run(res.instance)).catch(err => console.error("goui wasm boot failed:", err));
})();
</script>
`)
	if s.cfg.DevMode {
		buf.WriteString(devLiveReloadScript)
	}
	buf.WriteString("</body>\n</html>\n")
	return buf.Bytes()
}

func (s *Server) publicHandler() http.Handler {
	dir := s.cfg.PublicDir
	if !s.cfg.DevMode && s.cfg.DistDir != "" {
		distPub := filepath.Join(s.cfg.DistDir, "public")
		if info, err := os.Stat(distPub); err == nil && info.IsDir() {
			dir = distPub
		}
	}
	return http.StripPrefix("/public/", http.FileServer(http.Dir(dir)))
}

func (s *Server) handleDistAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/_goui/")
	if name == "" || strings.Contains(name, "..") || strings.Contains(name, "/") {
		http.NotFound(w, r)
		return
	}
	fullPath := filepath.Join(s.cfg.DistDir, "_goui", name)
	if strings.HasSuffix(name, ".wasm") {
		w.Header().Set("Content-Type", "application/wasm")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Vary", "Accept-Encoding")
		accept := r.Header.Get("Accept-Encoding")
		// Prefer pre-compressed brotli over gzip when supported by the browser.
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
  const es = new EventSource("/_goui/events");
  let overlay = null;
  function showError(msg) {
    if (!overlay) {
      overlay = document.createElement("pre");
      overlay.id = "__goui_err_overlay";
      overlay.style.cssText = "position:fixed;inset:0;margin:0;padding:24px;background:rgba(15,17,21,0.96);color:#f87171;font:14px/1.5 ui-monospace,SFMono-Regular,monospace;overflow:auto;z-index:99999;white-space:pre-wrap;";
      document.body.appendChild(overlay);
    }
    overlay.textContent = "goui build error:\n\n" + msg;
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
