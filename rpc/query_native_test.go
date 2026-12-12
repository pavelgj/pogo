//go:build !(js && wasm)

package rpc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

// A newer request supersedes the one in flight: the old fetch is cancelled
// (the server sees ctx.Done) and its response never reaches state.
func TestUseQuerySupersededFetchIsCancelled(t *testing.T) {
	slowStarted := make(chan struct{})
	slowCancelled := make(chan struct{})
	mux := http.NewServeMux()
	rpc.Handle(mux, searchRPC, func(ctx context.Context, req greetReq) (greetResp, error) {
		if req.Name == "slow" {
			close(slowStarted)
			select {
			case <-ctx.Done():
				close(slowCancelled)
			case <-time.After(5 * time.Second):
			}
		}
		return greetResp{Greeting: req.Name}, nil
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	rpc.DefaultBaseURL = ts.URL
	defer func() { rpc.DefaultBaseURL = "" }()

	// Renders happen on fetch goroutines; record them instead of reading the screen.
	var mu sync.Mutex
	var seen []string
	fastDone := make(chan struct{})
	comp := func(name string) ui.Node {
		return ui.C0(func(c *ui.Ctx) ui.Node {
			q := rpc.UseQuery(c, searchRPC, greetReq{Name: name})
			mu.Lock()
			defer mu.Unlock()
			if q.Data.Greeting != "" && !slices.Contains(seen, q.Data.Greeting) {
				seen = append(seen, q.Data.Greeting)
				if q.Data.Greeting == "fast" {
					close(fastDone)
				}
			}
			return ui.Div()
		})
	}
	s := uitest.Mount(comp("slow"))
	<-slowStarted
	s.Update(comp("fast"))
	<-fastDone
	<-slowCancelled
	time.Sleep(50 * time.Millisecond) // give a (buggy) late slow response time to land
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, []string{"fast"}) {
		t.Fatalf("rendered responses = %v, want only [fast]", seen)
	}
}
