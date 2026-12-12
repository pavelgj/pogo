//go:build !(js && wasm)

package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

type sessionInfo struct {
	User string `json:"user"`
}

type featureFlags struct {
	Beta bool `json:"beta"`
}

var (
	sessionData = app.DefineAppData[sessionInfo]("session")
	flagsData   = app.DefineAppData[featureFlags]("flags")
)

func newAppDataServer(t *testing.T) *httptest.Server {
	t.Helper()
	homeRoute := app.DefineRoute("/", "Home", func(c *ui.Ctx, _ struct{}) ui.Node {
		return ui.P(ui.Text("home"))
	})
	boomRoute := app.DefineRoute("/boom", "Boom", func(c *ui.Ctx, _ struct{}) ui.Node {
		return ui.P(ui.Text("unreachable"))
	})
	srv := app.NewServer(app.ServerConfig{
		Layout: func(c *ui.Ctx, page ui.Node) ui.Node {
			s := app.UseAppData(c, sessionData)
			f := app.UseAppData(c, flagsData)
			return ui.Div(ui.Header(ui.Textf("user:%s beta:%v", s.User, f.Beta)), ui.Main(page))
		},
	})
	srv.HandleAppData(sessionData, func(ctx context.Context, r *http.Request) (sessionInfo, error) {
		if r.URL.Query().Get("expired") == "1" {
			return sessionInfo{}, app.Redirect("/login")
		}
		return sessionInfo{User: "alice"}, nil
	})
	srv.HandleAppData(flagsData, func(ctx context.Context, r *http.Request) (featureFlags, error) {
		return featureFlags{Beta: true}, nil
	})
	srv.HandleRoute(homeRoute, func(ctx context.Context, r *http.Request) (struct{}, error) {
		return struct{}{}, nil
	})
	srv.HandleRoute(boomRoute, func(ctx context.Context, r *http.Request) (struct{}, error) {
		return struct{}{}, app.StatusError(http.StatusBadGateway, "upstream timeout")
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func getPageData(t *testing.T, url string) (int, app.PageData) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var pd app.PageData
	if err := json.NewDecoder(resp.Body).Decode(&pd); err != nil {
		t.Fatalf("decode %s: %v", url, err)
	}
	return resp.StatusCode, pd
}

func TestMultipleAppDataSpecsCompose(t *testing.T) {
	ts := newAppDataServer(t)

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "<header>user:alice beta:true</header>") {
		t.Fatalf("both app data values should reach Layout in SSR: %s", body)
	}

	_, pd := getPageData(t, ts.URL+"/_pogo/data?path=/")
	if string(pd.AppData["session"]) != `{"user":"alice"}` || string(pd.AppData["flags"]) != `{"beta":true}` {
		t.Fatalf("app data should be keyed by spec name: %v", pd.AppData)
	}

	// A redirect from the first loader still short-circuits.
	_, pd = getPageData(t, ts.URL+"/_pogo/data?path=/%3Fexpired%3D1")
	if pd.Redirect != "/login" {
		t.Fatalf("expected redirect from session loader, got %+v", pd)
	}
}

func TestDuplicateAppDataPanics(t *testing.T) {
	srv := app.NewServer(app.ServerConfig{})
	load := func(context.Context, *http.Request) (sessionInfo, error) { return sessionInfo{}, nil }
	srv.HandleAppData(sessionData, load)
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic on duplicate HandleAppData")
		}
	}()
	srv.HandleAppData(sessionData, load)
}

func TestRouteDataErrorsIncludeAppData(t *testing.T) {
	ts := newAppDataServer(t)
	for _, tc := range []struct {
		path   string
		status int
		msg    string
	}{
		{"/missing-page", http.StatusNotFound, "not found"},
		{"/boom", http.StatusBadGateway, "upstream timeout"},
	} {
		status, pd := getPageData(t, ts.URL+"/_pogo/data?path="+tc.path)
		if status != tc.status || pd.Status != tc.status || !strings.Contains(strings.ToLower(pd.Error), tc.msg) {
			t.Errorf("%s: got HTTP %d, payload %+v", tc.path, status, pd)
		}
		if pd.Path != tc.path || string(pd.AppData["session"]) != `{"user":"alice"}` {
			t.Errorf("%s: error payload should carry path and fresh app data: %+v", tc.path, pd)
		}
	}
}

func TestRouterDefaultsAreNoOpsInTests(t *testing.T) {
	page := func(c *ui.Ctx, _ struct{}) ui.Node {
		router := app.UseRouter(c)
		return ui.Div(
			ui.Button(ui.Data("testid", "go"), ui.OnClick(func() { router.Navigate("/admin") }), ui.Text("go")),
			ui.Button(ui.Data("testid", "reload"), ui.OnClick(func() { router.Reload() }), ui.Text("reload")),
		)
	}

	// Without a provided router: no panic.
	screen := uitest.Mount(ui.C(page, struct{}{}))
	screen.ByTestID("go").Click()
	screen.ByTestID("reload").Click()

	// With a test router: navigation is observable.
	var went string
	screen = uitest.Mount(app.RouterContext.Provide(
		app.RouterState{Path: "/login", Navigate: func(u string, _ ...app.NavOption) { went = u }},
		ui.C(page, struct{}{}),
	))
	screen.ByTestID("go").Click()
	if went != "/admin" {
		t.Fatalf("expected navigation to /admin, got %q", went)
	}
}
