//go:build !(js && wasm)

package rpc_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pavelgj/pogo/rpc"
)

func serveStream(t *testing.T, mux *http.ServeMux) {
	t.Helper()
	ts := httptest.NewServer(mux)
	rpc.DefaultBaseURL = ts.URL
	t.Cleanup(func() {
		rpc.DefaultBaseURL = ""
		ts.Close()
	})
}

func countServer(t *testing.T) {
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, countHandler)
	serveStream(t, mux)
}

func TestStreamRoundTrip(t *testing.T) {
	countServer(t)
	got, resp, err := collectCount(t, countReq{N: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []int{1, 2, 3}) || resp.Total != 6 {
		t.Fatalf("got chunks %v, total %d", got, resp.Total)
	}
}

func TestStreamErrors(t *testing.T) {
	countServer(t)

	t.Run("before first chunk keeps its status", func(t *testing.T) {
		got, _, err := collectCount(t, countReq{N: 0})
		wantHTTPError(t, err, 422, "n must be positive")
		if len(got) != 0 {
			t.Fatalf("got chunks %v", got)
		}
	})
	t.Run("in-band after chunks", func(t *testing.T) {
		got, _, err := collectCount(t, countReq{N: 5, FailAt: 3})
		wantHTTPError(t, err, 409, "failed at 3")
		if !reflect.DeepEqual(got, []int{1, 2}) {
			t.Fatalf("got chunks %v", got)
		}
	})
	t.Run("untyped errors are masked", func(t *testing.T) {
		_, _, err := collectCount(t, countReq{N: 2, Secret: true})
		wantHTTPError(t, err, 500, "Internal server error")
	})
	t.Run("panics become an error event", func(t *testing.T) {
		_, _, err := collectCount(t, countReq{N: 2, Panic: true})
		wantHTTPError(t, err, 500, "Internal server error")
	})
}

func TestStreamTruncated(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/count", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"message\":{\"i\":1}}\n\n")
	})
	serveStream(t, mux)

	got, _, err := collectCount(t, countReq{N: 3})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("got %v, want io.ErrUnexpectedEOF", err)
	}
	if !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("got chunks %v", got)
	}
}

func TestStreamClientCancel(t *testing.T) {
	sendErr := make(chan error, 1)
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, func(ctx context.Context, _ countReq, send func(countChunk) error) (countResp, error) {
		for i := 1; ; i++ {
			if err := send(countChunk{I: i}); err != nil {
				sendErr <- err
				return countResp{}, err
			}
			time.Sleep(5 * time.Millisecond)
		}
	})
	serveStream(t, mux)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	_, err := countRPC.Stream(ctx, countReq{}, func(countChunk) {
		if n++; n == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	select {
	case err := <-sendErr:
		if err == nil {
			t.Fatal("send succeeded after the client went away")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server handler kept sending after the client cancelled")
	}
}

func TestStreamKeepaliveAndHeaders(t *testing.T) {
	defer rpc.SetStreamKeepalive(10 * time.Millisecond)()
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, func(ctx context.Context, _ countReq, send func(countChunk) error) (countResp, error) {
		rpc.SetCookie(ctx, &http.Cookie{Name: "seen", Value: "1"})
		if err := send(countChunk{I: 1}); err != nil {
			return countResp{}, err
		}
		time.Sleep(60 * time.Millisecond)
		return countResp{Total: 1}, nil
	})
	serveStream(t, mux)

	// The client skips keepalive comments.
	got, resp, err := collectCount(t, countReq{})
	if err != nil || !reflect.DeepEqual(got, []int{1}) || resp.Total != 1 {
		t.Fatalf("got %v %v %v", got, resp, err)
	}

	// And they are on the wire, after headers set before the first send.
	res, err := http.Post(rpc.DefaultBaseURL+"/api/count", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q", ct)
	}
	if c := res.Header.Get("Set-Cookie"); !strings.HasPrefix(c, "seen=1") {
		t.Errorf("Set-Cookie = %q", c)
	}
	if !strings.Contains(string(body), ": keepalive\n\n") {
		t.Errorf("no keepalive in %q", body)
	}
}

func TestStreamKeepaliveBeforeFirstSend(t *testing.T) {
	defer rpc.SetStreamKeepalive(10 * time.Millisecond)()
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, func(ctx context.Context, _ countReq, send func(countChunk) error) (countResp, error) {
		time.Sleep(60 * time.Millisecond) // e.g. an LLM thinking before its first token
		if err := send(countChunk{I: 1}); err != nil {
			return countResp{}, err
		}
		return countResp{Total: 1}, nil
	})
	serveStream(t, mux)

	res, err := http.Post(rpc.DefaultBaseURL+"/api/count", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	ka, data := strings.Index(string(body), ": keepalive\n\n"), strings.Index(string(body), "data:")
	if ka < 0 || data < 0 || ka > data {
		t.Fatalf("want a keepalive before the first chunk, got %q", body)
	}
}

func TestStreamConcurrentSends(t *testing.T) {
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, func(ctx context.Context, _ countReq, send func(countChunk) error) (countResp, error) {
		var wg sync.WaitGroup
		for g := range 10 {
			wg.Go(func() {
				for i := range 20 {
					_ = send(countChunk{I: g*100 + i})
				}
			})
		}
		wg.Wait()
		return countResp{Total: 200}, nil
	})
	serveStream(t, mux)

	got, resp, err := collectCount(t, countReq{})
	if err != nil || len(got) != 200 || resp.Total != 200 {
		t.Fatalf("got %d chunks, %v, %v", len(got), resp, err)
	}
}

func TestStreamSendAfterReturn(t *testing.T) {
	leaked := make(chan func(countChunk) error, 1)
	mux := http.NewServeMux()
	rpc.HandleStream(mux, countRPC, func(_ context.Context, _ countReq, send func(countChunk) error) (countResp, error) {
		leaked <- send
		return countResp{}, send(countChunk{I: 1})
	})
	serveStream(t, mux)

	if _, _, err := collectCount(t, countReq{}); err != nil {
		t.Fatal(err)
	}
	if err := (<-leaked)(countChunk{I: 2}); err == nil {
		t.Fatal("send after the handler returned succeeded")
	}
}

func TestStreamGET(t *testing.T) {
	ep := rpc.DefineStream[countReq, countChunk, countResp]("GET", "/api/count")
	mux := http.NewServeMux()
	rpc.HandleStream(mux, ep, countHandler)
	serveStream(t, mux)

	var got []int
	resp, err := ep.Stream(context.Background(), countReq{N: 2}, func(ch countChunk) { got = append(got, ch.I) })
	if err != nil || !reflect.DeepEqual(got, []int{1, 2}) || resp.Total != 3 {
		t.Fatalf("got %v %v %v", got, resp, err)
	}

	res, err := http.Post(rpc.DefaultBaseURL+"/api/count", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusMethodNotAllowed || res.Header.Get("Allow") != "GET" {
		t.Fatalf("POST to a GET stream: %d, Allow %q", res.StatusCode, res.Header.Get("Allow"))
	}
}

func TestStreamRejectsNonStreamResponse(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/count", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html>")
	})
	serveStream(t, mux)

	if _, _, err := collectCount(t, countReq{}); err == nil || !strings.Contains(err.Error(), "text/event-stream") {
		t.Fatalf("got %v", err)
	}
}
