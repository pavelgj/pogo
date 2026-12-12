//go:build !(js && wasm)

package app

import (
	"fmt"
	"strings"

	"github.com/pavelgj/pogo/ui"
)

// defaultDocument is used when ServerConfig.Document is nil.
func defaultDocument(c *ui.Ctx, d DocumentParts) ui.Node {
	return ui.Html(ui.Lang("en"), d.HTMLAttrs,
		ui.Head(d.Head),
		ui.Body(d.BodyAttrs, d.App, d.Scripts),
	)
}

// documentParts builds the required document pieces for one response. hm has
// collected the page's UseTitle/UseRootAttr/UseBodyAttr calls; head.Title is the
// route's title, which the payload keeps unformatted so the client can re-apply
// the template itself.
func (s *Server) documentParts(hm *headManager, head Head, ssrHTML, safeJSON string) DocumentParts {
	headNodes := []ui.Node{
		ui.Meta(ui.Attr("charset", "utf-8")),
		ui.Meta(ui.Name("viewport"), ui.Attr("content", "width=device-width, initial-scale=1")),
		ui.El("title", ui.Text(hm.title())),
	}
	for _, t := range head.metaTags() {
		headNodes = append(headNodes, ui.Meta(ui.Attr(t.Attr, t.Key), ui.Attr("content", t.Content), ui.Attr(headMetaAttr, "")))
	}
	for _, css := range s.cfg.Stylesheets {
		headNodes = append(headNodes, ui.Link(ui.Rel("stylesheet"), ui.Href(resolveAsset(s.manifest.AssetMap, css))))
	}

	// ssrHTML and safeJSON are already rendered/escaped, so they go in as raw content.
	scripts := []ui.Node{
		ui.Script(ui.ID(pageDataID), ui.Type("application/json"), ui.UnsafeHTML(safeJSON)),
		ui.Script(ui.Src(s.manifest.WasmExecPath)),
		ui.Script(ui.UnsafeHTML(fmt.Sprintf(wasmBootScript, s.manifest.WasmPath))),
	}
	if s.cfg.DevMode {
		scripts = append(scripts, ui.Script(ui.UnsafeHTML(devLiveReloadScript)))
	}

	return DocumentParts{
		Head:      ui.Fragment(headNodes...),
		App:       ui.Div(ui.ID("app"), ui.UnsafeHTML(ssrHTML)),
		Scripts:   ui.Fragment(scripts...),
		HTMLAttrs: hm.attrs(headHTML),
		BodyAttrs: hm.attrs(headBody),
		assets:    s.manifest.AssetMap,
	}
}

// renderDocument renders the document for one response. provide wraps the
// document in the request's app data and router providers.
func (s *Server) renderDocument(hm *headManager, head Head, ssrHTML, safeJSON string, provide func(ui.Node) ui.Node) ([]byte, error) {
	doc := s.cfg.Document
	if doc == nil {
		doc = defaultDocument
	}
	out := "<!doctype html>\n" + ui.RenderToString(provide(ui.C(doc, s.documentParts(hm, head, ssrHTML, safeJSON))))
	// Cheap guard against a custom Document that drops the required parts: without
	// them the page would render but never hydrate, which is confusing to debug.
	if !strings.Contains(out, `<div id="app">`) || !strings.Contains(out, `id="`+pageDataID+`"`) {
		return nil, fmt.Errorf("pogo: ServerConfig.Document must render d.App and d.Scripts")
	}
	return []byte(out), nil
}

const pageDataID = "__POGO_DATA__"

// %q is the WASM URL.
const wasmBootScript = `
(function() {
  // jsi.Import uses this so dynamic import() works without CSP allowing eval.
  globalThis.__pogoImport = (u) => import(u);
  const go = new Go();
  const wasmURL = %q;
  const boot = WebAssembly.instantiateStreaming
    ? WebAssembly.instantiateStreaming(fetch(wasmURL), go.importObject)
        .catch(() => fetch(wasmURL).then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject)))
    : fetch(wasmURL).then(r => r.arrayBuffer()).then(b => WebAssembly.instantiate(b, go.importObject));
  boot.then(res => go.run(res.instance)).catch(err => console.error("pogo wasm boot failed:", err));
})();
`
