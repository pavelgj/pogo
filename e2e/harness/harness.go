// Package harness builds pogo apps with the pogo CLI from this checkout, runs them,
// and drives them in headless Chrome. Tests in the e2e module call Main from
// TestMain, then Start/Open for production builds, Dev for `pogo dev`, and Pogo for
// plain CLI runs.
package harness

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Compiler is a WASM compiler accepted by `pogo build --compiler`.
type Compiler string

const (
	Go     Compiler = "go"
	TinyGo Compiler = "tinygo"
)

var compilersFlag = flag.String("compilers", "go,tinygo", "comma-separated WASM compilers to test (go, tinygo)")

// RepoRoot is the pogo checkout the e2e module lives in.
var RepoRoot = func() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}()

var (
	workDir string // per-process scratch: pogo binary, build outputs
	pogoBin string
)

// Main sets up the shared scratch dir and pogo binary, runs the tests, and tears down
// Chrome and the scratch dir. Call it from TestMain.
func Main(m *testing.M) {
	flag.Parse()
	code := func() int {
		var err error
		workDir, err = os.MkdirTemp("", "pogo-e2e-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(workDir)
		pogoBin = filepath.Join(workDir, "pogo")
		cmd := exec.Command("go", "build", "-o", pogoBin, ".")
		cmd.Dir = RepoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "building pogo CLI: %v\n%s", err, out)
			return 1
		}
		defer closeBrowser()
		return m.Run()
	}()
	os.Exit(code)
}

// Compilers returns the compilers selected with -compilers. TinyGo is dropped (with a
// log line) when it isn't installed, unless E2E_REQUIRE_TINYGO=1, as in CI.
func Compilers(t testing.TB) []Compiler {
	t.Helper()
	var out []Compiler
	for _, name := range strings.Split(*compilersFlag, ",") {
		c := Compiler(strings.TrimSpace(name))
		switch c {
		case Go:
		case TinyGo:
			if _, err := exec.LookPath("tinygo"); err != nil {
				if os.Getenv("E2E_REQUIRE_TINYGO") == "1" {
					t.Fatal("tinygo not found and E2E_REQUIRE_TINYGO=1")
				}
				t.Log("tinygo not installed; skipping TinyGo builds")
				continue
			}
		case "":
			continue
		default:
			t.Fatalf("unknown compiler %q in -compilers", c)
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		t.Skip("no compilers selected")
	}
	return out
}

// ForEachCompiler runs fn as a subtest per selected compiler.
func ForEachCompiler(t *testing.T, fn func(t *testing.T, c Compiler)) {
	t.Helper()
	for _, c := range Compilers(t) {
		t.Run(string(c), func(t *testing.T) { fn(t, c) })
	}
}

// SkipIfShort skips browser and server tests under -short.
func SkipIfShort(t testing.TB) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping browser/server test in -short mode")
	}
}

// Abs resolves an app dir given relative to the e2e module (e.g. "testapp" or
// "../examples/chartjs").
func Abs(t testing.TB, dir string) string {
	t.Helper()
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(RepoRoot, "e2e", dir)
}

// Build selects how Start builds an app.
type Build struct {
	Compiler Compiler
	// Embed builds a single-file server (`pogo build --embed`). Start then runs it
	// from an otherwise empty directory, which proves nothing is read from disk.
	Embed bool
}

type buildResult struct {
	once sync.Once
	dir  string
	err  error
	log  string
}

var (
	buildsMu   sync.Mutex
	buildRunMu sync.Mutex
	builds     = map[string]*buildResult{}
)

// build runs `pogo build` once per (app, compiler, embed) per test process.
func build(t testing.TB, appDir string, b Build) string {
	t.Helper()
	key := fmt.Sprintf("%s|%s|%v", appDir, b.Compiler, b.Embed)
	buildsMu.Lock()
	res, ok := builds[key]
	if !ok {
		res = &buildResult{}
		builds[key] = res
	}
	buildsMu.Unlock()

	res.once.Do(func() {
		name := fmt.Sprintf("%s-%s", strings.NewReplacer("/", "_", ".", "_").Replace(filepath.Base(appDir)), b.Compiler)
		if b.Embed {
			name += "-embed"
		}
		res.dir = filepath.Join(workDir, "builds", name)
		args := []string{"build", "--dir", appDir, "--out", res.dir, "--compiler", string(b.Compiler)}
		if b.Embed {
			args = append(args, "--embed")
		}
		// Builds of one app dir share beforeBuild outputs and the _pogo_embed staging
		// dir, so run them one at a time.
		buildRunMu.Lock()
		defer buildRunMu.Unlock()
		start := time.Now()
		r := runPogo(appDir, nil, args...)
		res.log = r.Output
		if r.Err != nil {
			res.err = fmt.Errorf("pogo %s: %v\n%s", strings.Join(args, " "), r.Err, r.Output)
		}
		res.log += fmt.Sprintf("\n(built in %s)", time.Since(start).Round(time.Millisecond))
	})
	if res.err != nil {
		t.Fatal(res.err)
	}
	return res.dir
}

// App is a running production server.
type App struct {
	URL  string // e.g. http://127.0.0.1:41234
	Dist string // build output dir
	logs *syncBuffer
}

// Start builds the app (once per process) and runs its server on a free port until
// the test ends. Each call gets a fresh process, so server-side state is per test.
func Start(t testing.TB, dir string, b Build) *App {
	t.Helper()
	SkipIfShort(t)
	appDir := Abs(t, dir)
	dist := build(t, appDir, b)
	bin := filepath.Join(dist, "server")
	runDir := dist
	if b.Embed {
		runDir = t.TempDir()
		copyFile(t, bin, filepath.Join(runDir, "server"), 0o755)
		bin = filepath.Join(runDir, "server")
	}
	a := &App{Dist: dist, logs: &syncBuffer{}}
	a.URL = startProcess(t, a.logs, func(addr string) *exec.Cmd {
		cmd := exec.Command(bin)
		cmd.Dir = runDir
		cmd.Env = append(os.Environ(), "POGO_ADDR="+addr)
		return cmd
	}).url
	return a
}

// Logs returns the server's output so far.
func (a *App) Logs() string { return a.logs.String() }

// process is a server started by startProcess.
type process struct {
	url    string
	cmd    *exec.Cmd
	exited chan struct{} // closed once the process has been reaped
}

// startProcess launches a server via mk on a free port, waits until it answers HTTP,
// and stops it at cleanup. It retries when the port was grabbed in between.
func startProcess(t testing.TB, logs *syncBuffer, mk func(addr string) *exec.Cmd) *process {
	t.Helper()
	for attempt := 0; ; attempt++ {
		addr := freeAddr(t)
		cmd := mk(addr)
		cmd.Stdout = logs
		cmd.Stderr = logs
		setProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatalf("starting %s: %v", cmd.Path, err)
		}
		exited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(exited) }()
		t.Cleanup(func() {
			killProcessGroup(cmd)
			<-exited
			if t.Failed() {
				t.Logf("process output (%s):\n%s", cmd.Path, logs.String())
			}
		})
		url := "http://" + addr
		if waitHTTP(url, exited, 3*time.Minute) {
			return &process{url: url, cmd: cmd, exited: exited}
		}
		select {
		case <-exited:
			if attempt < 2 && strings.Contains(logs.String(), "address already in use") {
				continue
			}
			t.Fatalf("%s exited before serving:\n%s", cmd.Path, logs.String())
		default:
			t.Fatalf("%s did not serve %s in time:\n%s", cmd.Path, url, logs.String())
		}
	}
}

func waitHTTP(url string, exited <-chan struct{}, timeout time.Duration) bool {
	client := &http.Client{Timeout: 2 * time.Second, CheckRedirect: noRedirect}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			return false
		default:
		}
		if resp, err := client.Get(url + "/"); err == nil {
			resp.Body.Close()
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func freeAddr(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Response is a fully read HTTP response.
type Response struct {
	*http.Response
	Body string
}

// Get fetches path without following redirects.
func (a *App) Get(t testing.TB, path string) Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, a.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a.Do(t, req)
}

// Do sends req (whose URL may be relative to the app) without following redirects.
func (a *App) Do(t testing.TB, req *http.Request) Response {
	t.Helper()
	if req.URL.Host == "" {
		u, err := req.URL.Parse(a.URL + req.URL.String())
		if err != nil {
			t.Fatal(err)
		}
		req.URL = u
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return Response{Response: resp, Body: string(body)}
}

// Result is the outcome of a pogo CLI run.
type Result struct {
	Output string // combined stdout and stderr
	Err    error  // non-nil for a non-zero exit
}

// Pogo runs the pogo CLI in dir and returns its output; it doesn't fail the test on a
// non-zero exit, so callers can assert on failures.
func Pogo(t testing.TB, dir string, env []string, args ...string) Result {
	t.Helper()
	return runPogo(dir, env, args...)
}

func runPogo(dir string, env []string, args ...string) Result {
	cmd := exec.Command(pogoBin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return Result{Output: string(out), Err: err}
}

// PogoBin is the path of the pogo CLI built from this checkout.
func PogoBin() string { return pogoBin }

func copyFile(t testing.TB, src, dst string, mode os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		t.Fatal(err)
	}
}

// syncBuffer collects process output from several goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
