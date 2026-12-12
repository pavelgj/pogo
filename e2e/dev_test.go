package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pavelgj/pogo/e2e/harness"
)

// TestDev drives `pogo dev` on a copy of the testapp: CSS hot-swap that keeps WASM
// state, full reloads for other edits, the build-error page, and devProcesses cleanup.
func TestDev(t *testing.T) {
	dir := harness.CopyApp(t, "testapp")
	// beforeBuild only runs for `pogo build`, so seed its output by hand.
	writeFile(t, filepath.Join(dir, "public/generated.css"), ".generated-marker { color: rgb(1, 2, 3); }\n")

	// A devProcess that forks a grandchild, like `npx tailwindcss --watch` does. The
	// pid file lets us check that stopping pogo dev takes the grandchild down too.
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	watcher := filepath.Join(t.TempDir(), "watcher.sh")
	writeFile(t, watcher, fmt.Sprintf("sleep 120 &\necho $! > %q\necho \"watcher child=$!\"\nwait\n", pidFile))
	addToConfig(t, filepath.Join(dir, "pogo.json"), "devProcesses", []string{"sh " + watcher})

	dev := harness.Dev(t, dir)
	dev.WaitLog(t, "[sh] watcher child=")
	pid, err := strconv.Atoi(strings.TrimSpace(readFile(t, pidFile)))
	if err != nil {
		t.Fatal(err)
	}

	styles := dev.ReadFile(t, "public/styles.css")
	home := dev.ReadFile(t, "shared/home.go")
	bodyStyle := func(prop string) string {
		return `getComputedStyle(document.body).` + prop
	}

	p := dev.Open(t, "/")
	p.WaitText(tid("effect-runs"), "Mount effects: 1")
	for range 3 {
		p.Click(tid("inc"))
	}
	p.WaitText(tid("count"), "Count: 3 (doubled: 6)")
	p.Type(tid("note"), "draft")
	p.MustEval(`(() => {
		window.__guard = "alive";
		const ext = document.createElement("link");
		ext.rel = "stylesheet";
		ext.href = "https://example.invalid/fonts.css";
		document.head.appendChild(ext);
		return true;
	})()`)
	sheets := p.Count(`link[rel=stylesheet]`)

	// state checks that a CSS edit was applied in place, without a reload.
	state := func() {
		t.Helper()
		p.MustEval(`window.__guard === "alive"`)
		p.WaitText(tid("count"), "Count: 3 (doubled: 6)")
		p.MustEval(`document.querySelector('[data-testid=note]').value === "draft"`)
		if got := p.Count(`link[rel=stylesheet]`); got != sheets {
			t.Errorf("stylesheet links: %d, want %d", got, sheets)
		}
		p.MustEval(`document.querySelector('link[href="https://example.invalid/fonts.css"]') !== null`)
	}

	t.Run("css hot swap", func(t *testing.T) {
		dev.WriteFile(t, "public/styles.css", styles+"\n.testapp-body { border-top: 7px solid rgb(220, 38, 38); }\n")
		p.WaitEval(bodyStyle("borderTopWidth") + ` === "7px"`)
		state()

		// A second edit right after must apply too (cache-busted href, not a new link).
		time.Sleep(150 * time.Millisecond)
		dev.WriteFile(t, "public/styles.css", styles+"\n.testapp-body { border-top: 11px solid rgb(22, 163, 74); }\n")
		p.WaitEval(bodyStyle("borderTopWidth") + ` === "11px"`)
		state()

		// Tools like PostCSS write a temp file and rename it over the target.
		time.Sleep(150 * time.Millisecond)
		dev.WriteFileAtomic(t, "public/generated.css", ".testapp-body { border-bottom: 5px solid rgb(37, 99, 235); }\n")
		p.WaitEval(bodyStyle("borderBottomWidth") + ` === "5px"`)
		p.MustEval(bodyStyle("borderTopWidth") + ` === "11px"`)
		state()
	})

	t.Run("go and css together", func(t *testing.T) {
		// Both land inside one watcher debounce window; neither may be lost.
		dev.ReplaceInFile(t, "shared/home.go", `"Hello, "`, `"HotGo, "`)
		time.Sleep(15 * time.Millisecond)
		dev.WriteFile(t, "public/styles.css", styles+"\n.testapp-body { border-top: 13px solid rgb(147, 51, 234); }\n")
		p.WaitTextContains(tid("greeting"), "HotGo, ")
		p.WaitEval(bodyStyle("borderTopWidth") + ` === "13px"`)

		dev.WriteFile(t, "shared/home.go", home)
		p.WaitTextContains(tid("greeting"), "Hello, ")
		p.WaitHydrated()
	})

	t.Run("build error page", func(t *testing.T) {
		const marker = "renders.Current++ // dev_test.go inserts code after this line"
		dev.ReplaceInFile(t, "shared/home.go", marker, marker+"\n\t_ = brokenIdent")
		waitHTTP(t, dev.URL+"/", func(status int, body string) bool {
			return status == http.StatusInternalServerError && strings.Contains(body, "pogo build error")
		})
		dev.WriteFile(t, "shared/home.go", home)
		waitHTTP(t, dev.URL+"/", func(status int, _ string) bool { return status == http.StatusOK })
		// The open page reloads itself once the build is fixed.
		p.WaitText(tid("effect-runs"), "Mount effects: 1")
		p.WaitHydrated()
	})

	t.Run("repeated full page loads", func(t *testing.T) {
		// Each page holds a live-reload EventSource. Pages parked in the back/forward
		// cache must release it, or Chrome's 6-connections-per-host limit stalls the
		// 7th load.
		for i := range 8 {
			p.Goto([]string{"/about", "/"}[i%2])
		}
		// A page restored from the bfcache reconnects; the next subtest's reload
		// depends on it.
		p.Back()
		p.WaitPath("/about")
		p.WaitHydrated()
	})

	t.Run("full reload for other assets", func(t *testing.T) {
		for _, rel := range []string{"public/logo.svg", "public/vendor/format.mjs"} {
			p.MustEval(`(window.__guard = "alive")`)
			time.Sleep(150 * time.Millisecond)
			dev.WriteFile(t, rel, dev.ReadFile(t, rel)+"\n")
			p.WaitEval(`window.__guard === undefined`)
			p.WaitHydrated()
		}
	})

	t.Run("public stays inside public on disk", func(t *testing.T) {
		// Dotfiles, links to them, and directory listings are all 404, matching what
		// pogo build would ship.
		writeFile(t, filepath.Join(dir, "public/.env"), "TOKEN=hunter2\n")
		if err := os.Symlink(".env", filepath.Join(dir, "public/env.txt")); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/public/.env", "/public/env.txt", "/public/", "/public/vendor/"} {
			resp, err := http.Get(dev.URL + path)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound || strings.Contains(string(body), "hunter2") || strings.Contains(string(body), ".env") {
				t.Errorf("GET %s: %d %.120s", path, resp.StatusCode, body)
			}
		}
		for _, path := range []string{"/public/../pogo.json", "/public/%2e%2e/pogo.json", "/public/..%2fpogo.json"} {
			// Opaque on an absolute URL sends the path verbatim (no dot-segment cleanup).
			req, _ := http.NewRequest(http.MethodGet, dev.URL, nil)
			req.URL.Opaque = path
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK || strings.Contains(string(body), "devProcesses") {
				t.Errorf("GET %s: %d %.120s", path, resp.StatusCode, body)
			}
		}
	})

	t.Run("devProcesses stop with pogo dev", func(t *testing.T) {
		if !harness.ProcessAlive(pid) {
			t.Fatalf("watcher grandchild %d died early", pid)
		}
		dev.Interrupt(t)
		deadline := time.Now().Add(5 * time.Second)
		for harness.ProcessAlive(pid) {
			if time.Now().After(deadline) {
				t.Fatalf("grandchild %d still alive after pogo dev exited", pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// addToConfig sets key in a pogo.json file.
func addToConfig(t *testing.T, path, key string, value any) {
	t.Helper()
	var cfg map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg[key] = value
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(out)+"\n")
}

// waitHTTP polls url until ok accepts the response.
func waitHTTP(t *testing.T, url string, ok func(status int, body string) bool) {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second}
	deadline := time.Now().Add(60 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if ok(resp.StatusCode, string(body)) {
				return
			}
			last = fmt.Sprintf("%d %.200s", resp.StatusCode, body)
		} else {
			last = err.Error()
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out polling %s; last: %s", url, last)
}
