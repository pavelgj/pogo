//go:build !(js && wasm)

package app_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

type theme struct {
	Name string `json:"name"`
}

var themeData = app.DefineAppData[theme]("theme")

func getBody(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, string(body)
}

func TestCustomDocument(t *testing.T) {
	dist := fstest.MapFS{
		"manifest.json": {Data: []byte(`{
			"wasmPath": "/_pogo/app.abc.wasm",
			"wasmExecPath": "/_pogo/wasm_exec.def.js",
			"assetMap": {"/public/favicon.svg": "/public/favicon.123.svg", "/public/site.css": "/public/site.456.css"}
		}`)},
	}
	srv := app.NewServer(app.ServerConfig{
		DistFS:      dist,
		PublicDir:   "/nonexistent",
		Stylesheets: []string{"public/site.css"}, // no leading slash: still resolved
		Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
			th := app.UseAppData(c, themeData)
			return ui.Html(ui.Lang("de"), ui.Class(th.Name),
				ui.Head(d.Head,
					ui.Link(ui.Rel("icon"), ui.Href(d.Asset("/public/favicon.svg"))),
					ui.Link(ui.Rel("apple-touch-icon"), ui.Href(d.Asset("public/favicon.svg"))),
					ui.Script(ui.Src("https://cdn.example/tw.js")),
					ui.Script(ui.UnsafeHTML(`window.x = 1 < 2;`)),
				),
				ui.Body(ui.Class("bg-slate-950"), d.App, d.Scripts),
			)
		},
	})
	srv.HandleAppData(themeData, func(ctx context.Context, r *http.Request) (theme, error) {
		return theme{Name: "dark"}, nil
	})
	srv.HandleRoute(homeR, nil)
	h := srv.Handler()

	for _, path := range []string{"/", "/missing-page"} {
		_, body := getBody(t, h, path)
		for _, want := range []string{
			"<!doctype html>\n<html class=\"dark\" lang=\"de\"><head><meta charset=\"utf-8\">",
			`<link href="/public/favicon.123.svg" rel="icon">`,
			`<link href="/public/favicon.123.svg" rel="apple-touch-icon">`,
			`<link href="/public/site.456.css" rel="stylesheet">`,
			`<script src="https://cdn.example/tw.js"></script>`,
			`<script>window.x = 1 < 2;</script>`,
			`<body class="bg-slate-950"><div id="app">`,
			`<script src="/_pogo/wasm_exec.def.js"></script>`,
			`"/_pogo/app.abc.wasm"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %q in:\n%s", path, want, body)
			}
		}
		if strings.Index(body, `id="app"`) > strings.Index(body, `id="__POGO_DATA__"`) {
			t.Errorf("%s: payload must follow #app", path)
		}
	}
	// Asset falls back to the path when there is no hashed copy (dev, unknown file).
	if got := (app.DocumentParts{}).Asset("/public/x.png"); got != "/public/x.png" {
		t.Errorf("Asset fallback = %q", got)
	}
	// The leading slash is added even without a hashed copy, so hrefs never go
	// path-relative on nested routes; external URLs are untouched.
	if got := (app.DocumentParts{}).Asset("public/x.png"); got != "/public/x.png" {
		t.Errorf("Asset slash fix = %q", got)
	}
	if got := (app.DocumentParts{}).Asset("https://cdn.example/x.css"); got != "https://cdn.example/x.css" {
		t.Errorf("Asset external = %q", got)
	}
}

func TestDocumentMissingPartsIsAnError(t *testing.T) {
	srv := app.NewServer(app.ServerConfig{
		DevMode: true, // shows the error text; prod masks it
		Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
			return ui.Html(ui.Head(d.Head), ui.Body(d.App)) // forgot d.Scripts
		},
	})
	srv.HandleRoute(homeR, nil)
	code, body := getBody(t, srv.Handler(), "/")
	if code != http.StatusInternalServerError || !strings.Contains(body, "must render d.App and d.Scripts") {
		t.Fatalf("code=%d body=%q", code, body)
	}
}
