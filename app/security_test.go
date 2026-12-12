//go:build !(js && wasm)

package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

type vaultProps struct {
	Secret string `json:"secret"`
}

var (
	vaultR = app.DefineRoute("/vault", "Vault", func(c *ui.Ctx, p vaultProps) ui.Node { return ui.P(ui.Text(p.Secret)) })
	fileR  = app.DefineRoute("/files/:name", "File", func(c *ui.Ctx, p fileProps) ui.Node { return ui.P(ui.Text(p.Name)) })
	boomR  = app.DefineRoute("/boom", "Boom", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.Empty() })
)

type fileProps struct {
	Name string `json:"name"`
}

type echoReq struct {
	Msg string `json:"msg"`
}

var (
	echoRPC = rpc.Define[echoReq, echoReq]("POST", "/api/echo")
	failRPC = rpc.Define[struct{}, struct{}]("POST", "/api/fail")
)

func newSecurityServer(cfg app.ServerConfig) *app.Server {
	srv := app.NewServer(cfg)
	srv.HandleRoute(homeR, nil)
	srv.HandleRoute(vaultR, func(context.Context, *http.Request) (vaultProps, error) {
		return vaultProps{Secret: "gold"}, nil
	})
	srv.HandleRoute(fileR, func(_ context.Context, r *http.Request) (fileProps, error) {
		return fileProps{Name: app.Param(r, "name")}, nil
	})
	srv.HandleRoute(boomR, func(context.Context, *http.Request) (struct{}, error) {
		return struct{}{}, errors.New("db password is hunter2")
	})
	srv.HandleRPC(echoRPC, func(_ context.Context, req echoReq) (echoReq, error) { return req, nil })
	srv.HandleRPC(failRPC, func(context.Context, struct{}) (struct{}, error) {
		return struct{}{}, errors.New("db password is hunter2")
	})
	return srv
}

func serve(h http.Handler, req *http.Request) (*http.Response, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func dataURL(target string) string { return "/_pogo/data?path=" + url.QueryEscape(target) }

func TestMiddlewareSeesDataRequestTarget(t *testing.T) {
	srv := newSecurityServer(app.ServerConfig{})
	var seen []string
	srv.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = append(seen, fmt.Sprintf("%s?%s data=%v", r.URL.Path, r.URL.RawQuery, app.IsDataRequest(r)))
			if r.URL.Path == "/vault" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	h := srv.Handler()

	for _, target := range []string{"/vault", dataURL("/vault")} {
		resp, body := serve(h, httptest.NewRequest(http.MethodGet, target, nil))
		if resp.StatusCode != http.StatusForbidden || strings.Contains(body, "gold") {
			t.Errorf("GET %s: %d %q, want 403 from middleware", target, resp.StatusCode, body)
		}
	}
	resp, _ := serve(h, httptest.NewRequest(http.MethodGet, dataURL("/files/a?x=1"), nil))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("data for /files/a: %d", resp.StatusCode)
	}
	want := []string{"/vault? data=false", "/vault? data=true", "/files/a?x=1 data=true"}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Errorf("middleware saw %q, want %q", seen, want)
	}
}

func TestDataRequestRejectsNonLocalPaths(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{}).Handler()
	for _, target := range []string{"", "vault", "//evil.example/x", `/\evil.example`, "/\t/evil.example", "https://evil.example/"} {
		resp, body := serve(h, httptest.NewRequest(http.MethodGet, dataURL(target), nil))
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("path=%q: %d %s, want 400", target, resp.StatusCode, body)
		}
	}
	resp, _ := serve(h, httptest.NewRequest(http.MethodPost, dataURL("/vault"), nil))
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST data: %d, want 405", resp.StatusCode)
	}
}

func TestEscapedParamsMatchBetweenSSRAndData(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{}).Handler()
	_, ssr := serve(h, httptest.NewRequest(http.MethodGet, "/files/a%20b%2Fc", nil))
	if !strings.Contains(ssr, "<p>a b/c</p>") {
		t.Errorf("SSR param not unescaped: %s", ssr)
	}
	_, body := serve(h, httptest.NewRequest(http.MethodGet, dataURL("/files/a%20b%2Fc"), nil))
	var pd app.PageData
	if err := json.Unmarshal([]byte(body), &pd); err != nil {
		t.Fatal(err)
	}
	if pd.Params["name"] != "a b/c" || pd.Path != "/files/a%20b%2Fc" {
		t.Errorf("data: params=%v path=%q", pd.Params, pd.Path)
	}
}

func postJSON(path, contentType, body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

func TestRPCRequestValidation(t *testing.T) {
	h := newSecurityServer(app.ServerConfig{MaxBodyBytes: 64}).Handler()
	cases := []struct {
		name, contentType, body string
		want                    int
	}{
		{"ok", "application/json", `{"msg":"hi"}`, http.StatusOK},
		{"charset param", "application/json; charset=utf-8", `{"msg":"hi"}`, http.StatusOK},
		{"text/plain form", "text/plain", `{"msg":"hi"}=x`, http.StatusUnsupportedMediaType},
		{"no content type", "", `{"msg":"hi"}`, http.StatusUnsupportedMediaType},
		{"trailing garbage", "application/json", "{\"msg\":\"hi\"}=x\r\n", http.StatusBadRequest},
		{"second value", "application/json", `{"msg":"hi"} {}`, http.StatusBadRequest},
		{"trailing space", "application/json", "{\"msg\":\"hi\"}\n ", http.StatusOK},
		{"too large", "application/json", `{"msg":"` + strings.Repeat("x", 100) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		resp, body := serve(h, postJSON("/api/echo", tc.contentType, tc.body))
		if resp.StatusCode != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, resp.StatusCode, body, tc.want)
		}
	}
}

func TestCrossOriginProtection(t *testing.T) {
	cross := func() *http.Request {
		req := postJSON("/api/echo", "application/json", `{}`)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		return req
	}
	if resp, _ := serve(newSecurityServer(app.ServerConfig{}).Handler(), cross()); resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site POST: %d, want 403", resp.StatusCode)
	}
	same := postJSON("/api/echo", "application/json", `{}`)
	same.Header.Set("Sec-Fetch-Site", "same-origin")
	if resp, _ := serve(newSecurityServer(app.ServerConfig{}).Handler(), same); resp.StatusCode != http.StatusOK {
		t.Errorf("same-origin POST: %d, want 200", resp.StatusCode)
	}
	off := newSecurityServer(app.ServerConfig{DisableCrossOriginProtection: true}).Handler()
	if resp, _ := serve(off, cross()); resp.StatusCode != http.StatusOK {
		t.Errorf("cross-site POST with protection disabled: %d, want 200", resp.StatusCode)
	}
}

func TestUntypedErrorsAreMaskedInProd(t *testing.T) {
	for _, dev := range []bool{false, true} {
		h := newSecurityServer(app.ServerConfig{DevMode: dev}).Handler()
		reqs := map[string]*http.Request{
			"ssr":  httptest.NewRequest(http.MethodGet, "/boom", nil),
			"data": httptest.NewRequest(http.MethodGet, dataURL("/boom"), nil),
			"rpc":  postJSON("/api/fail", "application/json", `{}`),
		}
		for name, req := range reqs {
			resp, body := serve(h, req)
			leaked := strings.Contains(body, "hunter2")
			if resp.StatusCode != http.StatusInternalServerError || leaked != dev {
				t.Errorf("dev=%v %s: %d leaked=%v body=%q", dev, name, resp.StatusCode, leaked, body)
			}
		}
	}
}

func TestPagesArePrivateByDefault(t *testing.T) {
	user := app.DefineAppData[string]("user")
	srv := newSecurityServer(app.ServerConfig{})
	srv.HandleAppData(user, func(context.Context, *http.Request) (string, error) { return "ada", nil })
	h := srv.Handler()
	for _, path := range []string{"/", "/missing"} {
		resp, _ := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if got := resp.Header.Get("Cache-Control"); got != "private, no-cache" {
			t.Errorf("GET %s Cache-Control = %q", path, got)
		}
	}
	// Pages without app data can still read cookies in their loaders, so they get
	// the same default.
	resp, _ := serve(newSecurityServer(app.ServerConfig{}).Handler(), httptest.NewRequest(http.MethodGet, "/", nil))
	if got := resp.Header.Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("page without app data Cache-Control = %q", got)
	}
}

func TestSafeRedirectPath(t *testing.T) {
	for raw, want := range map[string]string{
		"/account?tab=2":           "/account?tab=2",
		"https://evil.example":     "/",
		"//evil.example":           "/",
		`/\evil.example`:           "/",
		"/\t/evil.example":         "/",
		"javascript://%0aalert(1)": "/",
		"account":                  "/",
		"":                         "/",
	} {
		if got := app.SafeRedirectPath(raw, "/"); got != want {
			t.Errorf("SafeRedirectPath(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestRedirectLocationsAreValidated(t *testing.T) {
	loginR := app.DefineRoute("/login", "Login", func(c *ui.Ctx, _ struct{}) ui.Node { return ui.Empty() })
	srv := app.NewServer(app.ServerConfig{})
	srv.HandleRoute(loginR, func(_ context.Context, r *http.Request) (struct{}, error) {
		return struct{}{}, app.Redirect(r.URL.Query().Get("to"))
	})
	h := srv.Handler()
	for to, want := range map[string]string{
		"/home":                    "/home",
		"https://accounts.example": "https://accounts.example",
		`/\evil.example`:           "",
		"//evil.example":           "",
		"javascript:alert(1)":      "",
	} {
		target := "/login?to=" + url.QueryEscape(to)
		resp, _ := serve(h, httptest.NewRequest(http.MethodGet, target, nil))
		if got := resp.Header.Get("Location"); got != want || (want == "" && resp.StatusCode != http.StatusInternalServerError) {
			t.Errorf("SSR redirect to %q: %d Location=%q", to, resp.StatusCode, got)
		}
		resp, body := serve(h, httptest.NewRequest(http.MethodGet, dataURL(target), nil))
		var pd app.PageData
		_ = json.Unmarshal([]byte(body), &pd)
		if pd.Redirect != want || (want == "" && resp.StatusCode != http.StatusInternalServerError) {
			t.Errorf("data redirect to %q: %d %+v", to, resp.StatusCode, pd)
		}
	}
}

func TestLinkSanitizesHref(t *testing.T) {
	html := ui.RenderToString(app.Link("javascript:alert(1)", ui.Text("x")))
	if strings.Contains(html, "javascript") || !strings.Contains(html, ui.BlockedURL) {
		t.Errorf("Link rendered %s", html)
	}
}
