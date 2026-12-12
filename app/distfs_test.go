//go:build !(js && wasm)

package app_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

func TestServerServesDistFS(t *testing.T) {
	dist := fstest.MapFS{
		"manifest.json": {Data: []byte(`{
			"wasmPath": "/_pogo/app.abc.wasm",
			"wasmExecPath": "/_pogo/wasm_exec.def.js",
			"assetMap": {"/public/site.css": "/public/site.123.css"}
		}`)},
		"_pogo/app.abc.wasm":     {Data: []byte("raw-wasm")},
		"_pogo/app.abc.wasm.br":  {Data: []byte("br-wasm")},
		"_pogo/wasm_exec.def.js": {Data: []byte("// exec")},
		"public/site.css":        {Data: []byte("body{}")},
		"public/site.123.css":    {Data: []byte("body{}")},
	}
	route := app.DefineRoute("/", "Home", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.Text("home") })
	srv := app.NewServer(app.ServerConfig{DistFS: dist, Stylesheets: []string{"/public/site.css"}, PublicDir: "/nonexistent"})
	srv.HandleRoute(route, nil)
	h := srv.Handler()

	get := func(path string, hdr ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	page := get("/").Body.String()
	for _, want := range []string{`/_pogo/app.abc.wasm`, `/_pogo/wasm_exec.def.js`, `/public/site.123.css`} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing manifest path %s", want)
		}
	}

	br := get("/_pogo/app.abc.wasm", "Accept-Encoding", "br, gzip")
	if br.Header().Get("Content-Encoding") != "br" || br.Body.String() != "br-wasm" {
		t.Errorf("brotli wasm: encoding=%q body=%q", br.Header().Get("Content-Encoding"), br.Body.String())
	}
	if ct := br.Header().Get("Content-Type"); ct != "application/wasm" {
		t.Errorf("wasm content-type = %q", ct)
	}
	plain := get("/_pogo/app.abc.wasm")
	if plain.Header().Get("Content-Encoding") != "" || plain.Body.String() != "raw-wasm" {
		t.Errorf("plain wasm: encoding=%q body=%q", plain.Header().Get("Content-Encoding"), plain.Body.String())
	}

	hashed := get("/public/site.123.css")
	if hashed.Code != http.StatusOK || !strings.Contains(hashed.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("hashed css: code=%d cache=%q", hashed.Code, hashed.Header().Get("Cache-Control"))
	}
	orig := get("/public/site.css")
	body, _ := io.ReadAll(orig.Body)
	if orig.Code != http.StatusOK || string(body) != "body{}" || orig.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("original css: code=%d cache=%q", orig.Code, orig.Header().Get("Cache-Control"))
	}

	if code := get("/_pogo/missing.js").Code; code != http.StatusNotFound {
		t.Errorf("missing asset code = %d", code)
	}
	if rec := get("/public/"); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "site.css") {
		t.Errorf("embedded public dir listed: code=%d", rec.Code)
	}
}
