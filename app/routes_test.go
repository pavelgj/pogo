//go:build !(js && wasm)

package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

type itemProps struct {
	ID string `json:"id"`
}

var (
	homeR  = app.DefineRoute("/", "Home", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.P(ui.Text("home")) })
	itemR  = app.DefineRoute("/items/:id", "Item", func(c *ui.Ctx, p itemProps) ui.Node { return ui.P(ui.Text(p.ID)) })
	aboutR = app.DefineRoute("/about", "About", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.P(ui.Text("about")) })
)

func loadItem(ctx context.Context, r *http.Request) (itemProps, error) {
	if app.Param(r, "id") == "missing" {
		return itemProps{}, app.NotFound()
	}
	return itemProps{ID: app.Param(r, "id")}, nil
}

func mustPanic(t *testing.T, wantSubstr string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		if r == nil {
			t.Fatalf("expected panic containing %q", wantSubstr)
		}
		if msg, _ := r.(string); !strings.Contains(msg, wantSubstr) {
			t.Fatalf("panic = %v, want substring %q", r, wantSubstr)
		}
	}()
	fn()
}

func TestRoutesListValidatesServerCoverage(t *testing.T) {
	routes := app.Routes(homeR, itemR, aboutR)

	t.Run("covered", func(t *testing.T) {
		srv := app.NewServer(app.ServerConfig{Routes: routes})
		srv.HandleRoute(homeR, nil)
		srv.HandleRoute(itemR, loadItem)
		srv.HandleRoute(aboutR, nil)
		_ = srv.Handler()
	})

	t.Run("listed route without handler", func(t *testing.T) {
		srv := app.NewServer(app.ServerConfig{Routes: routes})
		srv.HandleRoute(homeR, nil)
		mustPanic(t, "/items/:id, /about", func() { _ = srv.Handler() })
	})

	t.Run("handler for unlisted route", func(t *testing.T) {
		srv := app.NewServer(app.ServerConfig{Routes: app.Routes(homeR)})
		mustPanic(t, "missing from ServerConfig.Routes", func() { srv.HandleRoute(aboutR, nil) })
	})

	t.Run("no list means no validation", func(t *testing.T) {
		srv := app.NewServer(app.ServerConfig{})
		srv.HandleRoute(homeR, nil)
		_ = srv.Handler()
	})

	t.Run("duplicate handler", func(t *testing.T) {
		srv := app.NewServer(app.ServerConfig{})
		srv.HandleRoute(homeR, nil)
		mustPanic(t, "HandleRoute called twice for /", func() { srv.HandleRoute(homeR, nil) })
	})

	t.Run("duplicate in list", func(t *testing.T) {
		mustPanic(t, "lists /about twice", func() { app.Routes(aboutR, homeR, aboutR) })
	})
}

var pogoDataRe = regexp.MustCompile(`(?s)<script id="__POGO_DATA__" type="application/json">(.*?)</script>`)

func ssrPageData(t *testing.T, h http.Handler, path string) (int, app.PageData) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	m := pogoDataRe.FindSubmatch(body)
	if m == nil {
		t.Fatalf("%s: no __POGO_DATA__ in page", path)
	}
	var pd app.PageData
	if err := json.Unmarshal(m[1], &pd); err != nil {
		t.Fatalf("%s: decode page data: %v", path, err)
	}
	return rec.Code, pd
}

func TestSSRPayloadForClientChecks(t *testing.T) {
	build := func(dev bool) http.Handler {
		srv := app.NewServer(app.ServerConfig{DevMode: dev, Routes: app.Routes(homeR, itemR)})
		srv.HandleRoute(homeR, nil)
		srv.HandleRoute(itemR, loadItem)
		return srv.Handler()
	}

	// Error pages carry Status/Error so the client hydrates the error view, not the route page.
	code, pd := ssrPageData(t, build(false), "/items/missing")
	if code != http.StatusNotFound || pd.Status != http.StatusNotFound || pd.Error == "" {
		t.Errorf("404 page: code=%d status=%d error=%q", code, pd.Status, pd.Error)
	}
	if _, pd := ssrPageData(t, build(false), "/nope"); pd.Status != http.StatusNotFound {
		t.Errorf("unmatched page status = %d", pd.Status)
	}
	if _, pd := ssrPageData(t, build(false), "/items/7"); pd.Status != 0 || pd.Error != "" {
		t.Errorf("ok page has status=%d error=%q", pd.Status, pd.Error)
	}

	// The route list is a dev-only aid.
	if _, pd := ssrPageData(t, build(false), "/"); pd.Routes != nil {
		t.Errorf("prod page leaked routes: %v", pd.Routes)
	}
	if _, pd := ssrPageData(t, build(true), "/"); strings.Join(pd.Routes, ",") != "/,/items/:id" {
		t.Errorf("dev routes = %v", pd.Routes)
	}
}
