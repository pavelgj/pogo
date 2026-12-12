package shared

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
)

// CountReq asks the server to count from 1 to N, one chunk every DelayMs. FailAt
// (if set) makes it fail in-band once it reaches that number.
type CountReq struct {
	N       int `json:"n"`
	DelayMs int `json:"delayMs"`
	FailAt  int `json:"failAt,omitempty"`
}

type CountChunk struct {
	N int `json:"n"`
}

type CountResp struct {
	Total int `json:"total"`
}

// StreamStatus counts server handlers that saw their client go away, so tests
// can check that Cancel reaches the server.
type StreamStatus struct {
	Cancelled int `json:"cancelled"`
}

type StreamStatusReq struct{}

var (
	CountRPC        = rpc.DefineStream[CountReq, CountChunk, CountResp]("POST", "/api/count")
	StreamStatusRPC = rpc.Define[StreamStatusReq, StreamStatus]("GET", "/api/stream-status")
	StreamRoute     = app.DefineRoute("/stream", "Stream", StreamPage)
)

// StreamPage covers streaming RPCs: chunks rendered as they arrive, the final
// result, errors before (422) and after (409, in-band) the first chunk, and
// Cancel aborting the request on the server.
func StreamPage(c *ui.Ctx, _ struct{}) ui.Node {
	// The chunk callback outlives the render it came from, so append with a
	// functional update rather than closing over chunks.
	chunks, updateChunks := c.UseStateFunc([]int(nil))
	result, setResult := c.UseState("")
	count := rpc.UseStream(c, CountRPC)
	status := rpc.UseQuery(c, StreamStatusRPC, StreamStatusReq{},
		rpc.QueryOptions[StreamStatus]{Interval: 250 * time.Millisecond})

	run := func(req CountReq) {
		updateChunks(func([]int) []int { return nil })
		setResult("")
		count.Run(req, func(ch CountChunk) {
			updateChunks(func(prev []int) []int { return append(prev, ch.N) })
		}, func(r CountResp) {
			setResult("total=" + strconv.Itoa(r.Total))
		})
	}
	button := func(id, label string, req CountReq) ui.Node {
		return ui.Button(ui.Data("testid", id), ui.OnClick(func() { run(req) }), ui.Text(label))
	}

	parts := make([]string, len(chunks))
	for i, n := range chunks {
		parts[i] = strconv.Itoa(n)
	}
	return ui.Section(ui.Class("stack"), ui.Data("testid", "stream"),
		ui.H1(ui.Text("Stream")),
		ui.Div(ui.Class("row"),
			button("stream-run", "Count to 5", CountReq{N: 5, DelayMs: 100}),
			button("stream-slow", "Count forever", CountReq{N: 1000, DelayMs: 50}),
			button("stream-invalid", "Invalid", CountReq{N: 0}),
			button("stream-fail", "Fail at 3", CountReq{N: 5, DelayMs: 20, FailAt: 3}),
			ui.Button(ui.Data("testid", "stream-stop"), ui.Disabled(!count.Pending),
				ui.OnClick(count.Cancel), ui.Text("Stop")),
		),
		ui.P(ui.Data("testid", "stream-chunks"), ui.Text(strings.Join(parts, " "))),
		ui.P(ui.Data("testid", "stream-result"), ui.Text(result)),
		ui.P(ui.Data("testid", "stream-pending"), ui.Text(fmt.Sprintf("pending=%v", count.Pending))),
		ui.If(count.Err != nil, ui.P(ui.Class("error"), ui.Data("testid", "stream-error"), ui.Text(fmt.Sprint(count.Err)))),
		ui.P(ui.Data("testid", "stream-cancelled"), ui.Text("cancelled="+strconv.Itoa(status.Data.Cancelled))),
	)
}
