//go:build !(js && wasm)

package app_test

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/app"
	"github.com/pavelgj/pogo/ui"
)

func headLayout(c *ui.Ctx, page ui.Node) ui.Node {
	app.UseRootAttr(c, "data-theme", "dark")
	app.UseRootAttr(c, "data-unset", "") // no opinion: not rendered
	app.UseTitleTemplate(c, func(t string) string { return t + " - site" })
	return ui.Div(page)
}

var (
	headPlainR = app.DefineRoute("/plain", "Plain", func(c *ui.Ctx, _ struct{}) ui.Node {
		return ui.P(ui.Text("plain"))
	})
	headOverrideR = app.DefineRoute("/override", "Override", func(c *ui.Ctx, _ struct{}) ui.Node {
		app.UseRootAttr(c, "data-theme", "sepia") // nested caller wins over Layout
		app.UseBodyAttr(c, "class", "modal-open")
		app.UseTitle(c, "Custom")
		return ui.P(ui.Text("override"))
	})
	headEmptyTitleR = app.DefineRoute("/empty-title", "Route title", func(c *ui.Ctx, _ struct{}) ui.Node {
		app.UseTitle(c, "") // keeps the route title
		return ui.P(ui.Text("empty"))
	})
)

func TestHeadHooksSSR(t *testing.T) {
	srv := app.NewServer(app.ServerConfig{
		Layout: headLayout,
		Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
			// The document's own value comes first, so the hooks override it.
			return ui.Html(ui.Lang("en"), ui.Data("theme", "light"), d.HTMLAttrs,
				ui.Head(d.Head), ui.Body(ui.Class("base"), d.BodyAttrs, d.App, d.Scripts))
		},
	})
	srv.HandleRoute(headPlainR, nil)
	srv.HandleRoute(headOverrideR, nil)
	srv.HandleRoute(headEmptyTitleR, nil)
	h := srv.Handler()

	cases := []struct {
		path string
		want []string
		not  []string
	}{
		{"/plain", []string{
			// Layout's data-theme overrides the Document's; the base records it.
			`<html data-pogo-base="{&#34;data-theme&#34;:&#34;light&#34;}" data-theme="dark" lang="en">`,
			`<title>Plain - site</title>`,
			`<body class="base">`,
			// The payload keeps the route title; the client applies the template.
			`"title":"Plain"`,
		}, []string{`data-unset`}},
		{"/override", []string{
			`<html data-pogo-base="{&#34;data-theme&#34;:&#34;light&#34;}" data-theme="sepia" lang="en">`,
			`<title>Custom - site</title>`,
			// class is replaced, not merged; the client restores "base" later.
			`<body class="modal-open" data-pogo-base="{&#34;class&#34;:&#34;base&#34;}">`,
			`"title":"Override"`,
		}, nil},
		{"/empty-title", []string{`<title>Route title - site</title>`}, nil},
		{"/nope", []string{`<title>404 - Not Found - site</title>`, `data-theme="dark"`}, nil},
	}
	for _, tc := range cases {
		_, body := getBody(t, h, tc.path)
		for _, w := range tc.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q in:\n%s", tc.path, w, body)
			}
		}
		for _, n := range tc.not {
			if strings.Contains(body, n) {
				t.Errorf("%s: unexpected %q in:\n%s", tc.path, n, body)
			}
		}
	}
}

func TestDefaultDocumentHeadAttrs(t *testing.T) {
	srv := app.NewServer(app.ServerConfig{Layout: headLayout})
	srv.HandleRoute(headOverrideR, nil)
	_, body := getBody(t, srv.Handler(), "/override")
	// The default Document has no data-theme or body class, so the base is null.
	for _, w := range []string{
		`<html data-pogo-base="{&#34;data-theme&#34;:null}" data-theme="sepia" lang="en">`,
		`<body class="modal-open" data-pogo-base="{&#34;class&#34;:null}">`,
	} {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q in:\n%s", w, body)
		}
	}
}
