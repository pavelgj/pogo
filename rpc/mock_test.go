package rpc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pavelgj/pogo/rpc"
)

type greetReq struct {
	Name string `json:"name"`
}

type greetResp struct {
	Greeting string `json:"greeting"`
}

var greetRPC = rpc.Define[greetReq, greetResp]("POST", "/api/greet")

// Runs natively and under GOOS=js GOARCH=wasm, where Call would otherwise use fetch.
func TestMockInterceptsCall(t *testing.T) {
	rpc.Mock(t, greetRPC, func(_ context.Context, req greetReq) (greetResp, error) {
		if req.Name == "" {
			return greetResp{}, rpc.StatusError(422, "name required")
		}
		return greetResp{Greeting: "hi " + req.Name}, nil
	})

	got, err := greetRPC.Call(context.Background(), greetReq{Name: "ada"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Greeting != "hi ada" {
		t.Fatalf("got %q", got.Greeting)
	}

	_, err = greetRPC.Call(context.Background(), greetReq{})
	var he *rpc.HTTPError
	if !errors.As(err, &he) || he.Status != 422 || he.Message != "name required" {
		t.Fatalf("want 422 name required, got %v", err)
	}
}
