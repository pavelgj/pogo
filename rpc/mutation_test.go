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

// Unmounting while chunks and results land on other goroutines must not race
// (run with -race), and a Run fired after unmount must never call back.
func TestHooksUnmountWhileInFlight(t *testing.T) {
	streamEP := rpc.DefineStream[struct{}, int, int]("POST", "/api/race-stream")
	firstChunk := make(chan struct{}, 1)
	mux := http.NewServeMux()
	rpc.HandleStream(mux, streamEP, func(_ context.Context, _ struct{}, send func(int) error) (int, error) {
		for i := range 200 {
			if err := send(i); err != nil {
				return 0, err
			}
			if i == 0 {
				firstChunk <- struct{}{}
			}
		}
		return 200, nil
	})
	rpc.Handle(mux, greetRPC, func(context.Context, greetReq) (greetResp, error) { return greetResp{}, nil })
	ts := httptest.NewServer(mux)
	defer ts.Close()
	rpc.DefaultBaseURL = ts.URL
	defer func() { rpc.DefaultBaseURL = "" }()

	var late func()
	comp := func(c *ui.Ctx) ui.Node {
		st := rpc.UseStream(c, streamEP)
		m := rpc.UseMutation(c, greetRPC)
		late = func() {
			m.Run(greetReq{}, func(greetResp) { t.Error("mutation callback after unmount") })
			st.Run(struct{}{}, func(int) { t.Error("chunk callback after unmount") }, nil)
		}
		return ui.Button(ui.Data("testid", "go"), ui.OnClick(func() {
			st.Run(struct{}{}, func(int) {}, func(int) {})
			m.Run(greetReq{}, func(greetResp) {})
		}))
	}
	for range 10 {
		s := uitest.Mount(ui.C0(comp))
		s.ByTestID("go").Click()
		<-firstChunk
		s.Unmount()
	}
	late()
	time.Sleep(50 * time.Millisecond) // let any stray callback land
}
