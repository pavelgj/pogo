package ui

import (
	"fmt"
	"strings"
)

// Text creates a text node.
func Text(s string) Node {
	return Node{
		kind: KindText,
		text: s,
	}
}

// Textf creates a formatted text node.
func Textf(format string, args ...any) Node {
	return Text(fmt.Sprintf(format, args...))
}

// El creates an element node with the given HTML tag and items.
func El(tag string, items ...Item) Node {
	el := &Element{tag: strings.ToLower(tag)}
	for _, it := range items {
		if it != nil {
			it.applyTo(el)
		}
	}
	return Node{
		kind: KindElement,
		key:  el.key,
		el:   el,
	}
}

// Common HTML element builders.
func Div(items ...Item) Node      { return El("div", items...) }
func Span(items ...Item) Node     { return El("span", items...) }
func P(items ...Item) Node        { return El("p", items...) }
func H1(items ...Item) Node       { return El("h1", items...) }
func H2(items ...Item) Node       { return El("h2", items...) }
func H3(items ...Item) Node       { return El("h3", items...) }
func H4(items ...Item) Node       { return El("h4", items...) }
func A(items ...Item) Node        { return El("a", items...) }
func Button(items ...Item) Node   { return El("button", items...) }
func Input(items ...Item) Node    { return El("input", items...) }
func TextArea(items ...Item) Node { return El("textarea", items...) }
func Label(items ...Item) Node    { return El("label", items...) }
func Form(items ...Item) Node     { return El("form", items...) }
func Ul(items ...Item) Node       { return El("ul", items...) }
func Ol(items ...Item) Node       { return El("ol", items...) }
func Li(items ...Item) Node       { return El("li", items...) }
func Nav(items ...Item) Node      { return El("nav", items...) }
func Header(items ...Item) Node   { return El("header", items...) }
func Main(items ...Item) Node     { return El("main", items...) }
func Footer(items ...Item) Node   { return El("footer", items...) }
func Section(items ...Item) Node  { return El("section", items...) }
func Article(items ...Item) Node  { return El("article", items...) }
func Code(items ...Item) Node     { return El("code", items...) }
func Pre(items ...Item) Node      { return El("pre", items...) }
func Strong(items ...Item) Node   { return El("strong", items...) }
func Em(items ...Item) Node       { return El("em", items...) }
func Small(items ...Item) Node    { return El("small", items...) }
func Hr(items ...Item) Node       { return El("hr", items...) }
func Br(items ...Item) Node       { return El("br", items...) }
func Img(items ...Item) Node      { return El("img", items...) }
func Table(items ...Item) Node    { return El("table", items...) }
func Thead(items ...Item) Node    { return El("thead", items...) }
func Tbody(items ...Item) Node    { return El("tbody", items...) }
func Tr(items ...Item) Node       { return El("tr", items...) }
func Th(items ...Item) Node       { return El("th", items...) }
func Td(items ...Item) Node       { return El("td", items...) }
func Select(items ...Item) Node   { return El("select", items...) }
func Option(items ...Item) Node   { return El("option", items...) }

// Document-level elements, mainly for app.ServerConfig.Document. They render on
// the server only; the client never mounts outside #app. Browsers don't unescape
// <script> bodies, so pass inline code as ui.Script(ui.UnsafeHTML(js)), not ui.Text.
func Html(items ...Item) Node   { return El("html", items...) }
func Head(items ...Item) Node   { return El("head", items...) }
func Body(items ...Item) Node   { return El("body", items...) }
func Meta(items ...Item) Node   { return El("meta", items...) }
func Link(items ...Item) Node   { return El("link", items...) }
func Script(items ...Item) Node { return El("script", items...) }

// Attr sets an arbitrary HTML attribute.
func Attr(name, value string) Item {
	return itemFunc(func(el *Element) {
		el.setAttr(name, value)
	})
}

// BoolAttr sets a boolean HTML attribute when on is true.
func BoolAttr(name string, on bool) Item {
	return itemFunc(func(el *Element) {
		if on {
			el.setAttr(name, "")
		}
	})
}

// Class appends one or more space-separated CSS classes to the element.
// Calling Class multiple times on the same element merges classes cleanly.
func Class(names ...string) Item {
	return itemFunc(func(el *Element) {
		existing, _ := el.getAttr("class")
		if len(names) == 1 {
			n := strings.TrimSpace(names[0])
			if n == "" {
				return
			}
			if existing == "" {
				el.setAttr("class", n)
			} else {
				el.setAttr("class", existing+" "+n)
			}
			return
		}
		var parts []string
		if existing != "" {
			parts = append(parts, existing)
		}
		for _, n := range names {
			n = strings.TrimSpace(n)
			if n != "" {
				parts = append(parts, n)
			}
		}
		if len(parts) > 0 {
			el.setAttr("class", strings.Join(parts, " "))
		}
	})
}

func ID(id string) Item          { return Attr("id", id) }
func Href(url string) Item       { return Attr("href", url) }
func Src(url string) Item        { return Attr("src", url) }
func Alt(text string) Item       { return Attr("alt", text) }
func Type(t string) Item         { return Attr("type", t) }
func Name(n string) Item         { return Attr("name", n) }
func Placeholder(p string) Item  { return Attr("placeholder", p) }
func Title(t string) Item        { return Attr("title", t) }
func Role(r string) Item         { return Attr("role", r) }
func Style(css string) Item      { return Attr("style", css) }
func Target(t string) Item       { return Attr("target", t) }
func Rel(r string) Item          { return Attr("rel", r) }
func Data(name, val string) Item { return Attr("data-"+name, val) }
func Aria(name, val string) Item { return Attr("aria-"+name, val) }
func Disabled(on bool) Item      { return BoolAttr("disabled", on) }
func AutoFocus(on bool) Item     { return BoolAttr("autofocus", on) }
func Required(on bool) Item      { return BoolAttr("required", on) }
func Selected(on bool) Item      { return BoolAttr("selected", on) }
func Lang(l string) Item         { return Attr("lang", l) }
func Defer(on bool) Item         { return BoolAttr("defer", on) }
func Async(on bool) Item         { return BoolAttr("async", on) }

// Value sets both the HTML attribute (for SSR) and the live DOM property (for controlled inputs).
func Value(v string) Item {
	return itemFunc(func(el *Element) {
		el.setAttr("value", v)
		el.setProp("value", v)
	})
}

// Checked sets both the HTML attribute (for SSR) and the live DOM property (for checkboxes).
func Checked(on bool) Item {
	return itemFunc(func(el *Element) {
		if on {
			el.setAttr("checked", "")
		}
		el.setProp("checked", on)
	})
}

// UnsafeHTML sets raw, unescaped HTML inside an element (like React's dangerouslySetInnerHTML).
// Only pass trusted or sanitized HTML.
func UnsafeHTML(raw string) Item {
	return itemFunc(func(el *Element) {
		el.rawHTML = raw
		el.hasRaw = true
		el.setProp("innerHTML", raw)
	})
}

// AttachRef binds a DOMRef (created via c.UseDOMRef()) to this element when mounted.
func AttachRef(ref *DOMRef) Item {
	return itemFunc(func(el *Element) {
		el.domRef = ref
	})
}
