package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

// noWork keeps a developer's go.work from leaking into scaffolded apps.
var noWork = []string{"GOWORK=off"}

func TestCLIHelp(t *testing.T) {
	for _, sub := range [][]string{{}, {"new"}, {"dev"}, {"build"}, {"test"}, {"check"}} {
		args := append(sub, "--help")
		if r := harness.Pogo(t, t.TempDir(), nil, args...); r.Err != nil {
			t.Errorf("pogo %s: %v\n%s", strings.Join(args, " "), r.Err, r.Output)
		}
	}
}

// scaffold runs `pogo new` against this checkout and returns the app dir.
func scaffold(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sample-app")
	if r := harness.Pogo(t, t.TempDir(), nil, "new", dir, "--pogo-dir", harness.RepoRoot); r.Err != nil {
		t.Fatalf("pogo new: %v\n%s", r.Err, r.Output)
	}
	return dir
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestCLINew(t *testing.T) {
	dir := scaffold(t)
	if goMod := readFile(t, filepath.Join(dir, "go.mod")); !strings.Contains(goMod, "tool github.com/pavelgj/pogo") {
		t.Errorf("go.mod lacks the tool directive:\n%s", goMod)
	}

	// SEC-10: the dev server binds to loopback by default.
	var cfg struct{ Addr string }
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "pogo.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Addr, "127.0.0.1:") && !strings.HasPrefix(cfg.Addr, "localhost:") {
		t.Errorf("scaffolded addr %q is not loopback", cfg.Addr)
	}

	// SEC-18: module names can't inject code into generated imports.
	bad := filepath.Join(t.TempDir(), "bad")
	r := harness.Pogo(t, t.TempDir(), nil, "new", bad, "--module", "bad\"\n\t_ \"os", "--pogo-dir", harness.RepoRoot)
	if r.Err == nil || exists(filepath.Join(bad, "cmd/server/main.go")) {
		t.Errorf("pogo new accepted a malformed --module:\n%s", r.Output)
	}

	if r := harness.Pogo(t, dir, noWork, "check"); r.Err != nil {
		t.Errorf("pogo check on a fresh app: %v\n%s", r.Err, r.Output)
	}
}

// TestCLINewApp builds a fresh scaffold, runs it and clicks its button.
func TestCLINewApp(t *testing.T) {
	harness.SkipIfShort(t)
	dir := scaffold(t)
	if r := harness.Pogo(t, dir, noWork, "test"); r.Err != nil {
		t.Errorf("pogo test: %v\n%s", r.Err, r.Output)
	}
	app := harness.Start(t, dir, harness.Build{Compiler: harness.Go})
	p := app.Open(t, "/")
	p.Click(tid("inc"))
	p.WaitTextContains(".card", "Clicks: 1")
}

func TestCLICheck(t *testing.T) {
	dir := scaffold(t)
	writeFile(t, filepath.Join(dir, "badpkg/bad.go"), `package badpkg

import (
	"encoding/json"
	"regexp"
)

var R = regexp.MustCompile("a")

func M(v any) { _, _ = json.Marshal(v) }
`)
	homePath := filepath.Join(dir, "shared/home.go")
	home := readFile(t, homePath)
	writeFile(t, homePath, strings.NewReplacer(
		`import "github.com/pavelgj/pogo/ui"`, "import (\n\t\"sample-app/badpkg\"\n\n\t\"github.com/pavelgj/pogo/ui\"\n)",
		`count, setCount := c.UseState(0)`, "badpkg.M(badpkg.R)\n\tcount, setCount := c.UseState(0)",
	).Replace(home))

	// The client reaches regexp and encoding/json only through shared -> badpkg; the
	// report must show the whole chain.
	r := harness.Pogo(t, dir, noWork, "check")
	if r.Err == nil || !containsAll(r.Output, "-> sample-app/badpkg", "-> regexp", "-> encoding/json") {
		t.Errorf("pogo check should fail with import chains, got err=%v:\n%s", r.Err, r.Output)
	}

	// Heavy imports in _test.go files don't ship, so they're allowed.
	writeFile(t, homePath, home)
	testPath := filepath.Join(dir, "shared/home_test.go")
	writeFile(t, testPath, strings.NewReplacer(
		`"testing"`, "\"regexp\"\n\t\"testing\"",
		`func TestHomePage(t *testing.T) {`, "func TestHomePage(t *testing.T) {\n\t_ = regexp.MustCompile(\"x\")",
	).Replace(readFile(t, testPath)))
	if r := harness.Pogo(t, dir, noWork, "check"); r.Err != nil {
		t.Errorf("pogo check flagged a _test.go-only import: %v\n%s", r.Err, r.Output)
	}
}

func TestCLIBuildFailures(t *testing.T) {
	harness.SkipIfShort(t)
	dir := scaffold(t)
	cfgPath := filepath.Join(dir, "pogo.json")
	build := func(cfg string, extra ...string) harness.Result {
		t.Helper()
		writeFile(t, cfgPath, cfg)
		return harness.Pogo(t, dir, noWork, append([]string{"build", "--compiler", "go"}, extra...)...)
	}

	if r := build(`{"server":"./cmd/server","client":"./cmd/client","maxWasmGzip":"banana"}`); r.Err == nil || !strings.Contains(r.Output, "maxWasmGzip") {
		t.Errorf("invalid maxWasmGzip accepted:\n%s", r.Output)
	}

	r := build(`{"server":"./cmd/server","client":"./cmd/client","maxWasmGzip":"10KB"}`, "--embed")
	if r.Err == nil || strings.Contains(r.Output, "pogo build complete") || exists(filepath.Join(dir, "dist/server")) {
		t.Errorf("over-budget build should abort before linking the server:\n%s", r.Output)
	}

	if r := build(`{"server":"./cmd/server","client":"./cmd/client","beforeBuild":["exit 7"]}`); r.Err == nil || !strings.Contains(r.Output, "beforeBuild") {
		t.Errorf("failing beforeBuild didn't abort:\n%s", r.Output)
	}
}

// TestCLIEmbedRootPackage builds a server in the module root with no public dir: the
// output is a single binary and the source tree is left clean.
func TestCLIEmbedRootPackage(t *testing.T) {
	harness.SkipIfShort(t)
	dir := scaffold(t)
	if err := os.Rename(filepath.Join(dir, "cmd/server/main.go"), filepath.Join(dir, "main.go")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"cmd/server", "public"} {
		if err := os.RemoveAll(filepath.Join(dir, d)); err != nil {
			t.Fatal(err)
		}
	}
	// The scaffold's server links /public/styles.css; without a public dir that's
	// a dangling stylesheet, which is fine for this test.
	writeFile(t, filepath.Join(dir, "pogo.json"), `{"server":".","client":"./cmd/client"}`)
	if r := harness.Pogo(t, dir, noWork, "build", "--embed", "--compiler", "go"); r.Err != nil {
		t.Fatalf("pogo build --embed: %v\n%s", r.Err, r.Output)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "dist"))
	if len(entries) != 1 || entries[0].Name() != "server" {
		t.Errorf("dist should hold only the server binary, got %v", entries)
	}
	if exists(filepath.Join(dir, "_pogo_embed")) {
		t.Error("_pogo_embed staging dir left behind")
	}
}

// TestCLIPublicFiltering checks what `pogo build` refuses to ship from public/.
func TestCLIPublicFiltering(t *testing.T) {
	harness.SkipIfShort(t)
	dir := scaffold(t)
	// SEC-15: a symlink pointing outside public/ (here at a secrets file).
	writeFile(t, filepath.Join(dir, ".env"), "SECRET_KEY=leaked-via-symlink\n")
	if err := os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "public", "sym-leak.txt")); err != nil {
		t.Fatal(err)
	}
	// Dotfiles such as editor or OS droppings.
	writeFile(t, filepath.Join(dir, "public", ".DS_Store"), "junk")
	writeFile(t, filepath.Join(dir, "public", ".secret", "key.txt"), "hidden")

	if r := harness.Pogo(t, dir, noWork, "build", "--compiler", "go"); r.Err != nil {
		t.Fatalf("pogo build: %v\n%s", r.Err, r.Output)
	}
	pub := filepath.Join(dir, "dist", "public")
	for _, name := range []string{"sym-leak.txt", ".DS_Store", ".secret"} {
		if exists(filepath.Join(pub, name)) {
			t.Errorf("dist/public/%s was shipped", name)
		}
	}
	manifest := readFile(t, filepath.Join(dir, "dist", "manifest.json"))
	if strings.Contains(manifest, "sym-leak") || strings.Contains(manifest, ".DS_Store") {
		t.Errorf("manifest references filtered files:\n%s", manifest)
	}
	if !exists(filepath.Join(pub, "styles.css")) {
		t.Error("regular public files missing from dist")
	}
}
