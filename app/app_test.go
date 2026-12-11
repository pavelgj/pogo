package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

func TestMatchPattern(t *testing.T) {
	if params, ok := app.MatchPattern("/", "/"); !ok || len(params) != 0 {
		t.Fatalf("root match failed: ok=%v params=%v", ok, params)
	}
	if params, ok := app.MatchPattern("/todos/:id", "/todos/42"); !ok || params["id"] != "42" {
		t.Fatalf("param match failed: ok=%v params=%v", ok, params)
	}
	if _, ok := app.MatchPattern("/todos/:id", "/todos/42/extra"); ok {
		t.Fatal("expected mismatch on extra segment")
	}
}

func TestServerSSRDataAndRPC(t *testing.T) {
	type itemProps struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	itemRoute := app.DefineRoute("/items/:id", "Item", func(c *ui.Ctx, p itemProps) ui.Node {
		return ui.Div(ui.H1(ui.Textf("%s:%s", p.ID, p.Name)))
	})

	type echoReq struct {
		Msg string `json:"msg"`
	}
	type echoResp struct {
		Reply string `json:"reply"`
	}
	echoRPC := rpc.Define[echoReq, echoResp]("POST", "/api/echo")

	srv := app.NewServer(app.ServerConfig{
		Layout: func(c *ui.Ctx, page ui.Node) ui.Node {
			return ui.Main(page)
		},
	})
	srv.HandleRoute(itemRoute, func(ctx context.Context, r *http.Request) (itemProps, error) {
		return itemProps{ID: app.Param(r, "id"), Name: "Widget"}, nil
	})
	srv.HandleRPC(echoRPC, func(ctx context.Context, req echoReq) (echoResp, error) {
		return echoResp{Reply: "echo:" + req.Msg}, nil
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Test SSR HTML output + embedded __POGO_DATA__.
	resp, err := http.Get(ts.URL + "/items/99")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(resp.Body)
	html := string(bodyBytes)
	if !strings.Contains(html, "<main><div><h1>99:Widget</h1></div></main>") {
		t.Fatalf("unexpected SSR HTML: %s", html)
	}
	if !strings.Contains(html, `id="__POGO_DATA__"`) {
		t.Fatalf("missing __POGO_DATA__ script tag")
	}

	// 2. Test /_pogo/data endpoint for client-side navigation.
	dataResp, err := http.Get(ts.URL + "/_pogo/data?path=/items/7")
	if err != nil {
		t.Fatal(err)
	}
	defer dataResp.Body.Close()
	var pd app.PageData
	if err := json.NewDecoder(dataResp.Body).Decode(&pd); err != nil {
		t.Fatal(err)
	}
	if pd.Path != "/items/7" || pd.Params["id"] != "7" {
		t.Fatalf("unexpected page data: %+v", pd)
	}

	// 3. Test typed RPC round-trip.
	rpc.DefaultBaseURL = ts.URL
	defer func() { rpc.DefaultBaseURL = "" }()
	reply, err := echoRPC.Call(context.Background(), echoReq{Msg: "ping"})
	if err != nil {
		t.Fatal(err)
	}
	if reply.Reply != "echo:ping" {
		t.Fatalf("got %q, want echo:ping", reply.Reply)
	}
}

func TestQueryRedirectMiddlewareDynamicHeadAndStatusErrors(t *testing.T) {
	type detailProps struct {
		ID     string `json:"id"`
		Filter string `json:"filter"`
	}
	detailRoute := app.DefineRoute("/items/:id", "Default Title", func(c *ui.Ctx, p detailProps) ui.Node {
		r := app.UseRouter(c)
		return ui.Div(ui.Textf("id=%s q=%s", p.ID, r.QueryParam("filter")))
	}).WithHead(func(p detailProps) app.Head {
		return app.Head{
			Title:       "Item " + p.ID,
			Description: "Details for " + p.ID,
		}
	})

	secretRoute := app.DefineRoute("/secret", "Secret", func(c *ui.Ctx, _ struct{}) ui.Node {
		return ui.Div(ui.Text("secret"))
	})

	authRPC := rpc.Define[struct{}, struct{}]("POST", "/api/auth-only")

	srv := app.NewServer(app.ServerConfig{
		NotFoundView: func(c *ui.Ctx, path string) ui.Node {
			return ui.Div(ui.Text("Custom 404: " + path))
		},
	})
	srv.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Middleware", "applied")
			next.ServeHTTP(w, r)
		})
	})

	srv.HandleRoute(detailRoute, func(ctx context.Context, r *http.Request) (detailProps, error) {
		id := app.Param(r, "id")
		if id == "missing" {
			return detailProps{}, app.NotFound()
		}
		return detailProps{ID: id, Filter: r.URL.Query().Get("filter")}, nil
	})
	srv.HandleRoute(secretRoute, func(ctx context.Context, r *http.Request) (struct{}, error) {
		return struct{}{}, app.Redirect("/login")
	})
	srv.HandleRPC(authRPC, func(ctx context.Context, _ struct{}) (struct{}, error) {
		return struct{}{}, rpc.StatusError(http.StatusUnauthorized, "sign in required")
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Dynamic head + query + middleware.
	resp, err := http.Get(ts.URL + "/items/42?filter=active")
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(bodyBytes)
	if resp.Header.Get("X-Middleware") != "applied" {
		t.Fatal("middleware header missing")
	}
	if !strings.Contains(body, "<title>Item 42</title>") || !strings.Contains(body, `content="Details for 42"`) {
		t.Fatalf("missing dynamic head tags: %s", body)
	}
	if !strings.Contains(body, "id=42 q=active") {
		t.Fatalf("missing query param in SSR: %s", body)
	}

	// Query propagated through /_pogo/data.
	dataResp, err := http.Get(ts.URL + "/_pogo/data?path=" + url.QueryEscape("/items/42?filter=done"))
	if err != nil {
		t.Fatal(err)
	}
	var pd app.PageData
	_ = json.NewDecoder(dataResp.Body).Decode(&pd)
	dataResp.Body.Close()
	if pd.RawQuery != "filter=done" || pd.Head.Title != "Item 42" {
		t.Fatalf("unexpected /_pogo/data response: %+v", pd)
	}

	// Redirect on SSR (don't follow redirects) + on /_pogo/data.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	redirResp, err := noFollow.Get(ts.URL + "/secret")
	if err != nil {
		t.Fatal(err)
	}
	redirResp.Body.Close()
	if redirResp.StatusCode != http.StatusFound || redirResp.Header.Get("Location") != "/login" {
		t.Fatalf("expected 302 -> /login, got %d -> %q", redirResp.StatusCode, redirResp.Header.Get("Location"))
	}

	dataRedir, err := http.Get(ts.URL + "/_pogo/data?path=/secret")
	if err != nil {
		t.Fatal(err)
	}
	var pdRedir app.PageData
	_ = json.NewDecoder(dataRedir.Body).Decode(&pdRedir)
	dataRedir.Body.Close()
	if pdRedir.Redirect != "/login" {
		t.Fatalf("expected redirect=/login in PageData, got %+v", pdRedir)
	}

	// Loader app.NotFound renders custom 404 view with HTTP 404.
	nfResp, err := http.Get(ts.URL + "/items/missing")
	if err != nil {
		t.Fatal(err)
	}
	nfBytes, _ := io.ReadAll(nfResp.Body)
	nfResp.Body.Close()
	if nfResp.StatusCode != http.StatusNotFound || !strings.Contains(string(nfBytes), "Custom 404: /items/missing") {
		t.Fatalf("expected custom 404, got %d: %s", nfResp.StatusCode, string(nfBytes))
	}

	// Typed RPC StatusError preserves HTTP 401.
	rpc.DefaultBaseURL = ts.URL
	defer func() { rpc.DefaultBaseURL = "" }()
	_, err = authRPC.Call(context.Background(), struct{}{})
	var httpErr *rpc.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusUnauthorized || httpErr.Message != "sign in required" {
		t.Fatalf("expected 401 HTTPError, got %v", err)
	}
}
