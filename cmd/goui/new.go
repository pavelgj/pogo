package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func runNewCmd(args []string) error {
	var targetDir, modName, gouiDir string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--module" || a == "-module":
			if i+1 >= len(args) {
				return fmt.Errorf("--module requires a value")
			}
			modName = args[i+1]
			i++
		case strings.HasPrefix(a, "--module="):
			modName = strings.TrimPrefix(a, "--module=")
		case a == "--goui-dir" || a == "-goui-dir":
			if i+1 >= len(args) {
				return fmt.Errorf("--goui-dir requires a path")
			}
			gouiDir = args[i+1]
			i++
		case strings.HasPrefix(a, "--goui-dir="):
			gouiDir = strings.TrimPrefix(a, "--goui-dir=")
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %q", a)
		case targetDir == "":
			targetDir = a
		default:
			return fmt.Errorf("unexpected argument %q", a)
		}
	}
	if targetDir == "" {
		return fmt.Errorf("usage: goui new <dir> [--module name] [--goui-dir path]")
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

	replaceLine := ""
	if gouiDir != "" {
		absGoui, err := filepath.Abs(gouiDir)
		if err != nil {
			return err
		}
		replaceLine = fmt.Sprintf("\nreplace goui => %s\n", absGoui)
	}

	files := map[string]string{
		"go.mod": fmt.Sprintf("module %s\n\ngo 1.27.0\n\nrequire goui v0.0.0\n%s", mod, replaceLine),
		"goui.json": `{
  "server": "./cmd/server",
  "client": "./cmd/client",
  "public": "./public",
  "out": "./dist",
  "addr": ":3000",
  "compiler": "go"
}
`,
		".gitignore": "dist/\n.goui/\n*.wasm\n*.wasm.gz\n*.wasm.br\n",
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

import "goui/app"

type HomeProps struct {
	Greeting string ` + "`json:\"greeting\"`" + `
}

var HomeRoute = app.DefineRoute("/", "Home", HomePage)
`,
		"shared/home.go": `package shared

import "goui/ui"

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

	"goui/ui"
	"goui/uitest"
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
	"goui/app"
)

func main() {
	srv := app.NewServer(app.ServerConfig{
		Layout:      shared.Layout,
		Stylesheets: []string{"/public/styles.css"},
	})
	srv.HandleRoute(shared.HomeRoute, func(ctx context.Context, r *http.Request) (shared.HomeProps, error) {
		return shared.HomeProps{Greeting: "Welcome to goui"}, nil
	})
	log.Fatal(srv.ListenAndServe())
}
`, mod),
		"cmd/client/main.go": fmt.Sprintf(`//go:build js && wasm

package main

import (
	"%s/shared"
	"goui/app"
)

func main() {
	client := app.NewClient(shared.Layout)
	client.Register(shared.HomeRoute)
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

	fmt.Printf("Created new goui app in %s\n\nNext steps:\n  cd %s\n  goui dev\n", targetDir, strings.TrimSpace(targetDir))
	return nil
}
