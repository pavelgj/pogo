package rpc_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/uitest"
)

type countReq struct {
	N      int  `json:"n"`
	FailAt int  `json:"failAt,omitempty"`
	Secret bool `json:"secret,omitempty"`
	Panic  bool `json:"panic,omitempty"`
}

type countChunk struct {
	I int `json:"i"`
}

type countResp struct {
	Total int `json:"total"`
}

var countRPC = rpc.DefineStream[countReq, countChunk, countResp]("POST", "/api/count")

// countHandler sends 1..N, failing in the ways the request asks for.
func countHandler(_ context.Context, req countReq, send func(countChunk) error) (countResp, error) {
	if req.N <= 0 {
		return countResp{}, rpc.StatusError(422, "n must be positive")
	}
	total := 0
	for i := 1; i <= req.N; i++ {
		if i == req.FailAt {
			return countResp{}, rpc.StatusError(409, fmt.Sprintf("failed at %d", i))
		}
		if err := send(countChunk{I: i}); err != nil {
			return countResp{}, err
		}
		total += i
	}
	if req.Panic {
		panic("boom")
	}
	if req.Secret {
		return countResp{}, errors.New("db password is hunter2")
	}
	return countResp{Total: total}, nil
}

func collectCount(t *testing.T, req countReq) ([]int, countResp, error) {
	t.Helper()
	var got []int
	resp, err := countRPC.Stream(context.Background(), req, func(ch countChunk) { got = append(got, ch.I) })
	return got, resp, err
}

func wantHTTPError(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var he *rpc.HTTPError
	if !errors.As(err, &he) || he.Status != status || he.Message != msg {
		t.Fatalf("got %v, want HTTPError %d %q", err, status, msg)
	}
}

// Runs natively and under GOOS=js GOARCH=wasm.
func TestMockStream(t *testing.T) {
	rpc.MockStream(t, countRPC, countHandler)

	got, resp, err := collectCount(t, countReq{N: 3})
	if err != nil || !reflect.DeepEqual(got, []int{1, 2, 3}) || resp.Total != 6 {
		t.Fatalf("got %v %v %v", got, resp, err)
	}

	_, _, err = collectCount(t, countReq{N: 0})
	wantHTTPError(t, err, 422, "n must be positive")

	got, _, err = collectCount(t, countReq{N: 5, FailAt: 3})
	wantHTTPError(t, err, 409, "failed at 3")
	if !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("got chunks %v", got)
	}

	// Like Mock, plain errors are 400s with their text (tests aren't production).
	_, _, err = collectCount(t, countReq{N: 1, Secret: true})
	wantHTTPError(t, err, 400, "db password is hunter2")
}

func countView(onChunk func(s *rpc.Stream[countReq, countChunk, countResp])) ui.Node {
	return ui.C0(func(c *ui.Ctx) ui.Node {
		text, updateText := c.UseStateFunc("")
		total, setTotal := c.UseState(0)
		count := rpc.UseStream(c, countRPC)
		run := func(req countReq) {
			updateText(func(string) string { return "" })
			count.Run(req, func(ch countChunk) {
				updateText(func(prev string) string { return prev + fmt.Sprint(ch.I) })
				if onChunk != nil {
					onChunk(count)
				}
			}, func(r countResp) { setTotal(r.Total) })
		}
		errText := ""
		if count.Err != nil {
			errText = count.Err.Error()
		}
		return ui.Div(
			ui.Button(ui.Data("testid", "ok"), ui.OnClick(func() { run(countReq{N: 3}) })),
			ui.Button(ui.Data("testid", "fail"), ui.OnClick(func() { run(countReq{N: 5, FailAt: 3}) })),
			ui.Span(ui.Data("testid", "text"), ui.Text(text)),
			ui.Span(ui.Data("testid", "total"), ui.Text(fmt.Sprint(total))),
			ui.Span(ui.Data("testid", "err"), ui.Text(errText)),
			ui.Span(ui.Data("testid", "pending"), ui.Text(fmt.Sprint(count.Pending))),
		)
	})
}

func TestUseStream(t *testing.T) {
	rpc.MockStream(t, countRPC, countHandler)
	s := uitest.Mount(countView(nil))
	defer s.Unmount()

	s.ByTestID("ok").Click()
	if got := s.ByTestID("text").Text(); got != "123" {
		t.Fatalf("text = %q", got)
	}
	if got := s.ByTestID("total").Text(); got != "6" {
		t.Fatalf("total = %q", got)
	}
	if got := s.ByTestID("pending").Text(); got != "false" {
		t.Fatalf("pending = %q", got)
	}

	// Chunks before an in-band error stay; Err is set and onDone doesn't run.
	s.ByTestID("fail").Click()
	if got := s.ByTestID("text").Text(); got != "12" {
		t.Fatalf("text = %q", got)
	}
	if got := s.ByTestID("err").Text(); !strings.Contains(got, "failed at 3") {
		t.Fatalf("err = %q", got)
	}
	if got := s.ByTestID("total").Text(); got != "6" {
		t.Fatalf("total = %q", got)
	}
}

func TestUseStreamCancelDropsCallbacks(t *testing.T) {
	sendErr := errors.New("not called")
	rpc.MockStream(t, countRPC, func(ctx context.Context, req countReq, send func(countChunk) error) (countResp, error) {
		resp, err := countHandler(ctx, req, send)
		sendErr = err
		return resp, err
	})
	// Cancel from inside the first chunk callback: the handler's next send fails,
	// no more chunks arrive, and neither Err nor onDone fire.
	s := uitest.Mount(countView(func(st *rpc.Stream[countReq, countChunk, countResp]) { st.Cancel() }))
	defer s.Unmount()

	s.ByTestID("ok").Click()
	if got := s.ByTestID("text").Text(); got != "1" {
		t.Fatalf("text = %q", got)
	}
	if !errors.Is(sendErr, context.Canceled) {
		t.Fatalf("handler error = %v, want context.Canceled", sendErr)
	}
	if got := s.ByTestID("err").Text(); got != "" {
		t.Fatalf("err = %q", got)
	}
	if got := s.ByTestID("total").Text(); got != "0" {
		t.Fatalf("total = %q", got)
	}
	if got := s.ByTestID("pending").Text(); got != "false" {
		t.Fatalf("pending = %q", got)
	}
}
