package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
)

func runNewCmd(args []string) error {
	var targetDir, modName, pogoDir string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help" || a == "-help":
			fmt.Println(newUsage)
			return nil
		case a == "--module" || a == "-module":
			if i+1 >= len(args) {
				return fmt.Errorf("--module requires a value")
			}
			modName = args[i+1]
			i++
		case strings.HasPrefix(a, "--module="):
			modName = strings.TrimPrefix(a, "--module=")
		case a == "--pogo-dir" || a == "-pogo-dir":
			if i+1 >= len(args) {
				return fmt.Errorf("--pogo-dir requires a path")
			}
			pogoDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--pogo-dir="):
			pogoDir = strings.TrimPrefix(a, "--pogo-dir=")
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %q", a)
		case targetDir == "":
			targetDir = a
		default:
			return fmt.Errorf("unexpected argument %q", a)
		}
	}
	if targetDir == "" {
		return fmt.Errorf("missing <dir>\n\n%s", newUsage)
	}

	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(absTarget); err == nil {
		entries, _ := os.ReadDir(absTarget)
		if len(entries) > 0 {
			return fmt.Errorf("target directory %q already exists and is not empty", targetDir)
		}
	}

	mod := modName
	if mod == "" {
		mod = filepath.Base(absTarget)
	}
	if err := checkModulePath(mod); err != nil {
		if modName == "" {
			return fmt.Errorf("directory name %q is not a valid module path (%v); pass --module", mod, err)
		}
		return fmt.Errorf("--module %q: %v", mod, err)
	}

	// The tool directive makes `go tool pogo ...` run the CLI version pinned in go.mod.
	goMod := fmt.Sprintf("module %s\n\ngo 1.27.0\n\ntool github.com/pavelgj/pogo\n", mod)
	if pogoDir != "" {
		absPogo, err := filepath.Abs(pogoDir)
		if err != nil {
			return err
		}
		goMod += fmt.Sprintf("\nrequire github.com/pavelgj/pogo v0.0.0\n\nreplace github.com/pavelgj/pogo => %s\n", absPogo)
	} else if v := pogoVersion(); v != "" {
		// Pin the framework to the CLI version that scaffolded the app; otherwise
		// `go mod tidy` below resolves the latest release.
		goMod += fmt.Sprintf("\nrequire github.com/pavelgj/pogo %s\n", v)
	}

	files := map[string]string{
		"go.mod": goMod,
		"pogo.json": `{
  "server": "./cmd/server",
  "client": "./cmd/client",
  "public": "./public",
  "out": "./dist",
  "addr": "127.0.0.1:3000",
  "compiler": "go"
}
`,
		".gitignore": "dist/\n.pogo/\n_pogo_embed/\n*.wasm\n*.wasm.gz\n*.wasm.br\n",
		"public/styles.css": `:root {
  --bg: #0f1115;
  --surface: #171a21;
  --border: #262b36;
  --text: #e6e9ef;
  --accent: #38bdf8;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
}
body { margin: 0; background: var(--bg); color: var(--text); }
.shell { max-width: 720px; margin: 3rem auto; padding: 0 1.25rem; }
.card { background: var(--surface); border: 1px solid var(--border); border-radius: 10px; padding: 1.25rem; }
.btn { background: var(--accent); color: #08121a; border: 0; border-radius: 7px; padding: 0.5rem 1rem; font-weight: 600; cursor: pointer; }
`,
		"shared/routes.go": `package shared

import "github.com/pavelgj/pogo/app"

type HomeProps struct {
	Greeting string ` + "`json:\"greeting\"`" + `
}

var HomeRoute = app.DefineRoute("/", "Home", HomePage)

// Routes is shared by client.Register and ServerConfig.Routes so the two sides
// cannot drift; the server panics at startup if a listed route has no HandleRoute.
var Routes = app.Routes(HomeRoute)
`,
		"shared/home.go": `package shared

import "github.com/pavelgj/pogo/ui"

func Layout(c *ui.Ctx, page ui.Node) ui.Node {
	return ui.Main(ui.Class("shell"), page)
}

func HomePage(c *ui.Ctx, props HomeProps) ui.Node {
	count, setCount := c.UseState(0)
	return ui.Div(ui.Class("card"),
		ui.H1(ui.Text(props.Greeting)),
		ui.P(ui.Textf("Clicks: %d", count)),
		ui.Button(
			ui.Class("btn"),
			ui.Data("testid", "inc"),
			ui.OnClick(func() { setCount(count + 1) }),
			ui.Text("Click me"),
		),
	)
}
`,
		"shared/home_test.go": `package shared

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestHomePage(t *testing.T) {
	screen := uitest.Hydrate(ui.C(HomePage, HomeProps{Greeting: "Hello"}))
	screen.ByTestID("inc").Click()
	if !strings.Contains(screen.Text(), "Clicks: 1") {
		t.Fatalf("expected Clicks: 1, got %q", screen.Text())
	}
}
`,
		"cmd/server/main.go": fmt.Sprintf(`package main

import (
	"context"
	"log"
	"net/http"

	"%s/shared"
	"github.com/pavelgj/pogo/app"
)

func main() {
	srv := app.NewServer(app.ServerConfig{
		Layout:      shared.Layout,
		Stylesheets: []string{"/public/styles.css"},
		Routes:      shared.Routes,
	})
	srv.HandleRoute(shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{Greeting: "Welcome to pogo"}, nil
	})
	log.Fatal(srv.ListenAndServe())
}
`, mod),
		"cmd/client/main.go": fmt.Sprintf(`//go:build js && wasm

package main

import (
	"%s/shared"
	"github.com/pavelgj/pogo/app"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.Register(shared.Routes...)
	client.Hydrate("#app")
}
`, mod),
	}

	for rel, content := range files {
		full := filepath.Join(absTarget, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}

	if pogoDir == "" {
		// Resolve latest github.com/pavelgj/pogo dependency and populate go.sum.
		tidy := exec.Command("go", "mod", "tidy")
		tidy.Dir = absTarget
		if out, err := tidy.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "note: `go mod tidy` did not finish (%v):\n%s\nRun `cd %s && go mod tidy` manually.\n", err, strings.TrimSpace(string(out)), targetDir)
		}
	}

	fmt.Printf("Created new pogo app in %s\n\nNext steps:\n  cd %s\n  go tool pogo dev\n", targetDir, strings.TrimSpace(targetDir))
	return nil
}

const newUsage = `Usage: pogo new <dir> [--module name] [--pogo-dir path]

  --module    Go module path (default: base name of <dir>)
  --pogo-dir  use a local pogo checkout via a replace directive`

// pogoVersion reports the module version of the running CLI when it was installed or
// run from a published version (go run/install pkg@version). Local source builds report
// "(devel)" or a "+dirty" VCS stamp, which can't be used in a require directive.
func pogoVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok || bi.Main.Path != "github.com/pavelgj/pogo" {
		return ""
	}
	v := bi.Main.Version
	if v == "" || v == "(devel)" || strings.Contains(v, "+") {
		return ""
	}
	return v
}

// checkModulePath accepts a conservative subset of Go module paths. The path is
// pasted into go.mod and into generated Go source as an import string, so anything
// beyond these characters (quotes, newlines, spaces) could inject directives or code.
func checkModulePath(mod string) error {
	if mod == "" {
		return fmt.Errorf("module path is empty")
	}
	for _, c := range mod {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~/", c)
		if !ok {
			return fmt.Errorf("invalid character %q (allowed: letters, digits, - . _ ~ /)", c)
		}
	}
	for elem := range strings.SplitSeq(mod, "/") {
		switch {
		case elem == "":
			return fmt.Errorf("empty path element (leading, trailing or double slash)")
		case elem == "." || elem == "..":
			return fmt.Errorf("path element %q is not allowed", elem)
		case strings.HasPrefix(elem, ".") || strings.HasSuffix(elem, "."):
			return fmt.Errorf("path element %q can't start or end with a dot", elem)
		}
	}
	return nil
}
