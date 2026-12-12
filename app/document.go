package app

import (
	"strings"

	"github.com/pavelgj/pogo/ui"
)

// DocumentFunc renders the full HTML document around the app. It runs on the
// server only (never hydrated), inside the same app data and router providers as
// the page, so app.UseAppData and app.UseRouter work. It must render d.App and
// d.Scripts; d.Head should go inside <head>.
//
//	Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
//		return ui.Html(ui.Lang("en"), ui.Class("dark"),
//			ui.Head(d.Head, ui.Link(ui.Rel("icon"), ui.Href(d.Asset("/public/favicon.svg")))),
//			ui.Body(d.App, d.Scripts),
//		)
//	}
type DocumentFunc func(c *ui.Ctx, d DocumentParts) ui.Node

// DocumentParts are the pieces pogo needs in every document.
type DocumentParts struct {
	// Head holds charset, viewport, <title>, route-managed meta tags and
	// ServerConfig.Stylesheets.
	Head ui.Node
	// App is <div id="app"> with the server-rendered page; the client hydrates it.
	App ui.Node
	// Scripts carries the page payload, WASM boot code and (in dev) live reload.
	// Keep it after App so the payload is parsed before the client starts.
	Scripts ui.Node

	assets map[string]string
}

// Asset returns the content-hashed URL of a /public file in prod builds (served
// immutable) and the path unchanged otherwise, e.g. d.Asset("/public/favicon.svg").
// "public/x" is treated as "/public/x"; a relative href would break on nested routes.
func (d DocumentParts) Asset(path string) string {
	return resolveAsset(d.assets, path)
}

// resolveAsset maps a /public path to its hashed URL, leaving anything else
// (external URLs, unknown files) as-is apart from the leading-slash fix.
func resolveAsset(assets map[string]string, path string) string {
	if strings.HasPrefix(path, "public/") {
		path = "/" + path
	}
	if mapped, ok := assets[path]; ok {
		return mapped
	}
	return path
}
