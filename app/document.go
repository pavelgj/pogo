package app

import (
	"strings"

	"github.com/pavelgj/pogo/ui"
)

// DocumentFunc renders the full HTML document around the app. It runs on the
// server only (never hydrated), inside the same app data and router providers as
// the page, so app.UseAppData and app.UseRouter work. It must render d.App and
// d.Scripts; d.Head should go inside <head>, d.HTMLAttrs on <html> and
// d.BodyAttrs on <body>.
//
//	Document: func(c *ui.Ctx, d app.DocumentParts) ui.Node {
//		return ui.Html(ui.Lang("en"), ui.Class("dark"), d.HTMLAttrs,
//			ui.Head(d.Head, ui.Link(ui.Rel("icon"), ui.Href(d.Asset("/public/favicon.svg")))),
//			ui.Body(d.BodyAttrs, d.App, d.Scripts),
//		)
//	}
//
// The document can't change on the client. Attributes or a title that change
// at runtime (a theme, an unread count) come from app.UseRootAttr,
// app.UseBodyAttr, app.UseTitle and app.UseTitleTemplate in Layout or a page.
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
	// HTMLAttrs and BodyAttrs carry the page's app.UseRootAttr and
	// app.UseBodyAttr values. Put them after the document's own attributes so
	// they win. A document that drops them still gets the values once the client
	// starts, just a frame late (a theme flash).
	HTMLAttrs ui.Item
	BodyAttrs ui.Item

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
