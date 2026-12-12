package rpc_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

var searchRPC = rpc.Define[greetReq, greetResp]("GET", "/api/search")

// Runs natively and under GOOS=js GOARCH=wasm (mocks are synchronous on both).
func TestUseQueryFetchesPollsAndRefetches(t *testing.T) {
	calls := 0
	rpc.Mock(t, searchRPC, func(_ context.Context, req greetReq) (greetResp, error) {
		calls++
		return greetResp{Greeting: fmt.Sprintf("%s#%d", req.Name, calls)}, nil
	})
	clock := uitest.NewClock()
	comp := func(c *ui.Ctx) ui.Node {
		name, setName := c.UseState("ada")
		q := rpc.UseQuery(c, searchRPC, greetReq{Name: name}, rpc.QueryOptions[greetResp]{Interval: time.Second})
		return ui.Div(
			ui.Span(ui.Data("testid", "out"), ui.Text(q.Data.Greeting)),
			ui.Input(ui.Data("testid", "name"), ui.Value(name), ui.OnInput(setName)),
			ui.Button(ui.Data("testid", "refetch"), ui.OnClick(q.Refetch)),
		)
	}
	s := uitest.Mount(ui.C0(comp), uitest.WithClock(clock))
	out := func() string { return s.ByTestID("out").Text() }

	if got := out(); got != "ada#1" {
		t.Fatalf("after mount = %q", got)
	}
	clock.Advance(2 * time.Second)
	if got := out(); got != "ada#3" {
		t.Fatalf("after two polls = %q", got)
	}
	s.ByTestID("name").Input("bob")
	if got := out(); got != "bob#4" {
		t.Fatalf("after request change = %q", got)
	}
	s.ByTestID("refetch").Click()
	if got := out(); got != "bob#5" {
		t.Fatalf("after Refetch = %q", got)
	}
	s.Unmount()
	if clock.Pending() != 0 {
		t.Fatalf("unmount left %d timers", clock.Pending())
	}
}

func TestUseQueryInitialAndErrors(t *testing.T) {
	fail := false
	rpc.Mock(t, searchRPC, func(_ context.Context, req greetReq) (greetResp, error) {
		if fail {
			return greetResp{}, rpc.StatusError(503, "down")
		}
		return greetResp{Greeting: "fetched"}, nil
	})
	var last *rpc.Query[greetResp]
	comp := func(c *ui.Ctx) ui.Node {
		last = rpc.UseQuery(c, searchRPC, greetReq{}, rpc.QueryOptions[greetResp]{Initial: &greetResp{Greeting: "loader"}})
		return ui.Div()
	}
	uitest.Mount(ui.C0(comp))
	if last.Data.Greeting != "loader" || last.Loading || last.Fetching {
		t.Fatalf("Initial should skip the first fetch, got %+v", *last)
	}
	fail = true
	last.Refetch()
	if last.Err == nil || last.Data.Greeting != "loader" || last.Loading {
		t.Fatalf("a failed refetch should set Err and keep Data, got %+v", *last)
	}
	fail = false
	last.Refetch()
	if last.Err != nil || last.Data.Greeting != "fetched" {
		t.Fatalf("a successful refetch should clear Err, got %+v", *last)
	}
}
