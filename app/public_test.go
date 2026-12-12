//go:build !(js && wasm)

package app_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavelgj/pogo/app"
)

func TestPublicHidesDotfiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"styles.css":               "body{}",
		".env":                     "SECRET=1",
		".DS_Store":                "x",
		".git/config":              "x",
		"icons/.hidden.svg":        "x",
		".well-known/security.txt": "Contact: x",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := app.NewServer(app.ServerConfig{PublicDir: dir, DistDir: "/nonexistent"})

	for path, want := range map[string]int{
		"/public/styles.css":               http.StatusOK,
		"/public/.well-known/security.txt": http.StatusOK,
		"/public/.env":                     http.StatusNotFound,
		"/public/.DS_Store":                http.StatusNotFound,
		"/public/.git/config":              http.StatusNotFound,
		"/public/icons/.hidden.svg":        http.StatusNotFound,
		// Directories are never listed.
		"/public/":       http.StatusNotFound,
		"/public/icons/": http.StatusNotFound,
		"/public/icons":  http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}
