package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func runDevCmd(args []string) error {
	fsFlags := flag.NewFlagSet("dev", flag.ContinueOnError)
	dir := fsFlags.String("dir", ".", "project directory")
	addrOverride := fsFlags.String("addr", "", "dev server listen address")
	compilerOverride := fsFlags.String("compiler", "", "wasm compiler: go or tinygo")
	if err := fsFlags.Parse(args); err != nil {
		return err
	}

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(absDir)
	if err != nil {
		return err
	}
	if *addrOverride != "" {
		cfg.Addr = *addrOverride
	}
	if *compilerOverride != "" {
		cfg.Compiler = *compilerOverride
	}
	if err := checkToolchain(cfg.Compiler); err != nil {
		return err
	}

	wasmExecPath, err := findWasmExec(cfg.Compiler)
	if err != nil {
		return err
	}

	devTmpDir := filepath.Join(absDir, ".pogo", "dev")
	if err := os.MkdirAll(devTmpDir, 0o755); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	runner := &devRunner{
		dir:          absDir,
		cfg:          cfg,
		tmpDir:       devTmpDir,
		wasmPath:     filepath.Join(devTmpDir, "app.wasm"),
		serverBin:    filepath.Join(devTmpDir, "server"),
		wasmExecPath: wasmExecPath,
		hub:          newSSEHub(),
	}
	defer runner.stopApp()

	// Started before the first build so generated assets (e.g. CSS) are usually
	// ready by the first page load; a later write triggers a reload anyway.
	procs := startDevProcesses(absDir, cfg.DevProcesses)
	defer procs.stop()

	// Initial build + boot.
	runner.rebuild(nil, true)

	// Start file watcher (watches both project dir and workspace module root if parent).
	watchRoot := findModuleRoot(absDir)
	go runner.watchLoop(ctx, watchRoot)

	listenAddr := devListenAddr(cfg.Addr)
	handler := runner.handler()
	if isLoopbackAddr(listenAddr) {
		handler = devHostGuard(handler)
	}
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Printf("pogo dev server ready at %s (watching %s)", formatDevURL(listenAddr), watchRoot)
	if isLoopbackAddr(listenAddr) {
		log.Printf("listening on %s only; use --addr 0.0.0.0:<port> to reach it from other devices", listenAddr)
	} else {
		log.Printf("listening on %s; the dev server is reachable from the network", listenAddr)
	}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type devRunner struct {
	dir          string
	cfg          Config
	tmpDir       string
	wasmPath     string
	serverBin    string
	wasmExecPath string
	hub          *sseHub

	mu           sync.RWMutex
	appCmd       *exec.Cmd
	appTarget    *url.URL
	proxy        *httputil.ReverseProxy
	lastBuildErr string
	// lastDepWarnings is only touched from rebuild, which the watcher serializes.
	lastDepWarnings string
}

func (r *devRunner) rebuild(changed []string, compileGo bool) {
	start := time.Now()
	if !compileGo {
		if cssOnly(changed) {
			// The browser re-fetches its stylesheets in place, keeping component state.
			r.hub.broadcast("css", "")
			log.Printf("hot-swapped CSS")
			return
		}
		r.hub.broadcast("reload", "asset")
		log.Printf("reloaded static asset")
		return
	}

	var wg sync.WaitGroup
	var wasmErr, srvErr error
	var depWarnings []depWarning
	wg.Add(3)
	go func() {
		defer wg.Done()
		wasmErr = buildWASM(r.dir, r.cfg, r.wasmPath, false)
	}()
	go func() {
		defer wg.Done()
		srvErr = buildServer(r.dir, r.cfg.Server, r.serverBin, false)
	}()
	go func() {
		defer wg.Done()
		// Errors are ignored: a broken package surfaces in the wasm build above.
		depWarnings, _ = checkClientDeps(r.dir, r.cfg.Client)
	}()
	wg.Wait()
	r.reportDepWarnings(depWarnings)

	var errMsgs []string
	if wasmErr != nil {
		errMsgs = append(errMsgs, wasmErr.Error())
	}
	if srvErr != nil {
		errMsgs = append(errMsgs, srvErr.Error())
	}
	if len(errMsgs) > 0 {
		combined := strings.Join(errMsgs, "\n\n")
		r.mu.Lock()
		r.lastBuildErr = combined
		r.mu.Unlock()
		log.Printf("build failed:\n%s", combined)
		r.hub.broadcast("build_error", combined)
		return
	}

	if err := r.restartApp(); err != nil {
		r.mu.Lock()
		r.lastBuildErr = err.Error()
		r.mu.Unlock()
		log.Printf("failed to start app server: %v", err)
		r.hub.broadcast("build_error", err.Error())
		return
	}

	r.mu.Lock()
	r.lastBuildErr = ""
	r.mu.Unlock()
	log.Printf("rebuilt and restarted in %s", time.Since(start).Round(time.Millisecond))
	r.hub.broadcast("reload", "ok")
}

// reportDepWarnings logs heavy client imports when the set changes, so a new
// dependency is flagged right away without repeating on every save.
func (r *devRunner) reportDepWarnings(warnings []depWarning) {
	var b strings.Builder
	for _, w := range warnings {
		b.WriteString("warning: " + w.String())
	}
	msg := b.String()
	if msg == r.lastDepWarnings {
		return
	}
	r.lastDepWarnings = msg
	if msg == "" {
		log.Printf("client imports are clean again")
		return
	}
	log.Printf("heavy client imports detected:\n%s", msg)
}

func (r *devRunner) restartApp() error {
	r.stopApp()

	port, err := pickFreePort()
	if err != nil {
		return err
	}
	appAddr := fmt.Sprintf("127.0.0.1:%d", port)
	pubDir := r.cfg.Public
	if !filepath.IsAbs(pubDir) {
		pubDir = filepath.Join(r.dir, pubDir)
	}

	cmd := exec.Command(r.serverBin)
	cmd.Dir = r.dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"POGO_ADDR="+appAddr,
		"POGO_DEV=1",
		"POGO_PUBLIC_DIR="+pubDir,
	)
	if err := cmd.Start(); err != nil {
		return err
	}

	if err := waitForTCP(appAddr, 5*time.Second); err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return fmt.Errorf("app server did not become ready on %s: %w", appAddr, err)
	}

	target, _ := url.Parse("http://" + appAddr)
	proxy := httputil.NewSingleHostReverseProxy(target)

	r.mu.Lock()
	r.appCmd = cmd
	r.appTarget = target
	r.proxy = proxy
	r.mu.Unlock()
	return nil
}

func (r *devRunner) stopApp() {
	r.mu.Lock()
	cmd := r.appCmd
	r.appCmd = nil
	r.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}

func (r *devRunner) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_pogo/events", r.hub.serveHTTP)
	mux.HandleFunc("GET /_pogo/app.wasm", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/wasm")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, req, r.wasmPath)
	})
	mux.HandleFunc("GET /_pogo/wasm_exec.js", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, req, r.wasmExecPath)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		r.mu.RLock()
		buildErr := r.lastBuildErr
		proxy := r.proxy
		r.mu.RUnlock()

		if buildErr != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintf(w, `<!doctype html><html><body style="margin:0;background:#0f1115;color:#f87171;font:14px/1.5 ui-monospace,monospace;padding:24px;"><pre>pogo build error:

%s</pre><script>
let es;
const connect = () => { es = new EventSource("/_pogo/events"); es.addEventListener("reload", () => location.reload()); };
addEventListener("pagehide", () => { if (es) { es.close(); es = null; } });
addEventListener("pageshow", (e) => { if (e.persisted && !es) connect(); });
connect();
</script></body></html>`, html.EscapeString(buildErr))
			return
		}
		if proxy == nil {
			http.Error(w, "dev server starting...", http.StatusServiceUnavailable)
			return
		}
		proxy.ServeHTTP(w, req)
	})
	return mux
}

func (r *devRunner) watchLoop(ctx context.Context, root string) {
	prev := snapshotTree(root)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			curr := snapshotTree(root)
			changed, goChanged := diffSnapshots(prev, curr)
			if len(changed) > 0 {
				prev = curr
				log.Printf("changed: %s", strings.Join(changed, ", "))
				r.rebuild(changed, goChanged)
			}
		}
	}
}

type fileSig struct {
	modTime int64
	size    int64
}

func snapshotTree(root string) map[string]fileSig {
	out := make(map[string]fileSig)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == ".pogo" || name == "dist" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isWatchedFile(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = fileSig{modTime: info.ModTime().UnixNano(), size: info.Size()}
		return nil
	})
	return out
}

func diffSnapshots(prev, curr map[string]fileSig) (changed []string, goChanged bool) {
	for path, sig := range curr {
		if old, ok := prev[path]; !ok || old != sig {
			changed = append(changed, path)
			if strings.HasSuffix(path, ".go") || path == "go.mod" {
				goChanged = true
			}
		}
	}
	for path := range prev {
		if _, ok := curr[path]; !ok {
			changed = append(changed, path)
			if strings.HasSuffix(path, ".go") || path == "go.mod" {
				goChanged = true
			}
		}
	}
	return changed, goChanged
}

// cssOnly reports whether every changed file is a stylesheet, so a hot swap is enough.
func cssOnly(changed []string) bool {
	for _, p := range changed {
		if filepath.Ext(p) != ".css" {
			return false
		}
	}
	return len(changed) > 0
}

func isWatchedFile(name string) bool {
	if name == "go.mod" || name == "pogo.json" {
		return true
	}
	switch filepath.Ext(name) {
	case ".go", ".css", ".html", ".svg", ".js", ".mjs":
		return true
	default:
		return false
	}
}

func findModuleRoot(start string) string {
	dir := start
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return start
		}
		dir = parent
	}
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func waitForTCP(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("timeout waiting for %s", addr)
}

// devListenAddr resolves the dev server listen address. A bare ":port" binds
// to loopback: the dev server serves source-derived builds, error overlays and
// a reload stream, so exposing it on the network has to be explicit
// ("0.0.0.0:3000" or a specific interface).
func devListenAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	return addr
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	return isLoopbackHost(host)
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// devHostGuard rejects requests whose Host header isn't a loopback name. A
// loopback bind alone doesn't stop DNS rebinding: a malicious page can point
// its own hostname at 127.0.0.1 and then read dev responses same-origin. Only
// applied for loopback binds; an explicit network bind is reached by LAN
// names and IPs we can't enumerate.
func devHostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !isLoopbackHost(host) {
			http.Error(w, "pogo dev: unexpected Host header "+strconv.Quote(r.Host)+"; the dev server only answers to localhost (use --addr 0.0.0.0:3000 to expose it)", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func formatDevURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "http://" + addr
	}
	switch {
	case host == "" || host == "0.0.0.0" || host == "::" || isLoopbackHost(host):
		host = "localhost"
	case strings.Contains(host, ":"):
		host = "[" + host + "]"
	}
	return "http://" + host + ":" + port
}

type sseEvent struct {
	name string
	data string
}

type sseHub struct {
	mu      sync.Mutex
	clients map[chan sseEvent]struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{clients: make(map[chan sseEvent]struct{})}
}

func (h *sseHub) broadcast(name, data string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev := sseEvent{name: name, data: data}
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *sseHub) serveHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseEvent, 4)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\n", ev.name)
			for _, line := range strings.Split(ev.data, "\n") {
				_, _ = fmt.Fprintf(w, "data: %s\n", line)
			}
			_, _ = fmt.Fprint(w, "\n")
			flusher.Flush()
		}
	}
}
