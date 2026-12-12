//go:build !(js && wasm)

package rpc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

func TestMutationCancelledOnUnmount(t *testing.T) {
	started := make(chan struct{})
	serverErr := make(chan error, 1)
	mux := http.NewServeMux()
	rpc.Handle(mux, greetRPC, func(ctx context.Context, _ greetReq) (greetResp, error) {
		close(started)
		select {
		case <-ctx.Done():
			serverErr <- ctx.Err()
		case <-time.After(5 * time.Second):
			serverErr <- nil
		}
		return greetResp{}, nil
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	rpc.DefaultBaseURL = ts.URL
	defer func() { rpc.DefaultBaseURL = "" }()

	s := uitest.Mount(ui.C0(func(c *ui.Ctx) ui.Node {
		m := rpc.UseMutation(c, greetRPC)
		return ui.Button(ui.Data("testid", "go"), ui.OnClick(func() { m.Run(greetReq{Name: "ada"}, nil) }))
	}))
	s.ByTestID("go").Click()
	<-started
	s.Unmount()
	if err := <-serverErr; err == nil {
		t.Fatal("server request was not cancelled when the component unmounted")
	}
}
