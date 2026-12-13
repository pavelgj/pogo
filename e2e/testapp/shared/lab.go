package shared

import (
	"fmt"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/rpc"
	"github.com/pavelgj/pogo/ui"
	"github.com/pavelgj/pogo/wire"
)

// LargeInt is above 2^53, so it only survives if no layer routes it through a JS number.
const LargeInt int64 = 9007199254740993

// LabPage checks wire encoding on both paths (SSR props and an RPC round trip) and
// lets tests feed arbitrary strings to router.Navigate.
func LabPage(c *ui.Ctx, props LabProps) ui.Node {
	router := app.UseRouter(c)
	echo := rpc.UseMutation(c, EchoRPC)
	echoed, setEchoed := c.UseState("")
	target, setTarget := c.UseState("")
	// A nested UseRootAttr outranks Layout's while this page is mounted. "" means
	// no opinion, so the hook runs unconditionally and Layout's theme shows through.
	// ?preview= seeds the select, which must show it even when the page is mounted
	// on the client (Back into /lab), not just hydrated.
	preview, setPreview := c.UseState(props.Preview)
	app.UseRootAttr(c, "data-theme", preview)
	// Body attrs are restored to the Document's own values on unmount, even when
	// /lab was the page SSR rendered them into. Values replace rather than merge,
	// so data-* suits page state; the class override has to repeat the base class.
	app.UseBodyAttr(c, "data-page", "lab")
	app.UseBodyAttr(c, "class", "testapp-body lab-body")
	runEcho := func() {
		note := "hi"
		req := Payload{
			Text:     "héllo <b>",
			Bytes:    []byte{0, 1, 2, 254, 255},
			Raw:      wire.RawMessage(`{"nested":true}`),
			NilSlice: nil,
			Empty:    []string{},
			Labels:   map[string]int{"x": 1},
			Large:    LargeInt,
			Note:     &note,
			Secret:   "client-secret", // json:"-", must not be sent
		}
		echo.Run(req, func(p Payload) { setEchoed(describePayload(p)) })
	}

	return ui.Section(ui.Class("stack"),
		ui.H1(ui.Text("Lab")),
		ui.P(ui.Data("testid", "lab-initial"), ui.Text(describePayload(props.Initial))),
		ui.P(ui.Data("testid", "lab-cancelled"), ui.Text(fmt.Sprintf("cancelled loads: %d", props.CancelledLoads))),
		// The loader holds this one for 1.5s, so tests can supersede it mid-flight.
		app.Link("/lab?slowMs=1500", ui.Data("testid", "nav-slow"), ui.Text("Slow reload")),
		ui.Button(ui.Data("testid", "run-echo"), ui.OnClick(runEcho), ui.Text("Echo")),
		ui.If(echoed != "", ui.P(ui.Data("testid", "echo-result"), ui.Text(echoed))),
		ui.If(echo.Err != nil, ui.P(ui.Data("testid", "echo-error"), ui.Text(fmt.Sprint(echo.Err)))),
		ui.Div(ui.Class("row"),
			ui.Input(ui.Data("testid", "nav-target"), ui.Type("text"), ui.Value(target), ui.OnInput(setTarget)),
			// Navigate only accepts same-origin paths; anything else is ignored with a
			// console error, which the security tests rely on.
			ui.Button(ui.Data("testid", "nav-go"), ui.OnClick(func() { router.Navigate(target) }), ui.Text("Go")),
		),
		ui.Div(ui.Class("row"),
			ui.Label(ui.Text("Preview theme "),
				ui.Select(ui.Data("testid", "preview-theme"), ui.Value(preview), ui.OnChange(setPreview),
					ui.Option(ui.Value(""), ui.Text("(saved)")),
					ui.Option(ui.Value("sepia"), ui.Text("sepia")),
					ui.Option(ui.Value("contrast"), ui.Text("contrast")),
				)),
		),
	)
}

func describePayload(p Payload) string {
	note := "nil"
	if p.Note != nil {
		note = *p.Note
	}
	return fmt.Sprintf("text=%s bytes=%v raw=%s nilIsNil=%t emptyLen=%d labels=%v large=%d note=%s secret=%q",
		p.Text, p.Bytes, p.Raw, p.NilSlice == nil, len(p.Empty), p.Labels, p.Large, note, p.Secret)
}
