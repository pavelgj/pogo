package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"goui/app"
	"goui/rpc"
	"goui/ui"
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

	// 1. Test SSR HTML output + embedded __GOUI_DATA__.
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
	if !strings.Contains(html, `id="__GOUI_DATA__"`) {
		t.Fatalf("missing __GOUI_DATA__ script tag")
	}

	// 2. Test /_goui/data endpoint for client-side navigation.
	dataResp, err := http.Get(ts.URL + "/_goui/data?path=/items/7")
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
