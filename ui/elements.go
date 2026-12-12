package ui

import (
	"fmt"
	"strconv"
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
// It panics if tag is not a valid element name.
func El(tag string, items ...Item) Node {
	tag = strings.ToLower(tag)
	checkTagName("ui.El", tag)
	el := &Element{tag: tag}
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
func H5(items ...Item) Node       { return El("h5", items...) }
func H6(items ...Item) Node       { return El("h6", items...) }
func Aside(items ...Item) Node    { return El("aside", items...) }
func Kbd(items ...Item) Node      { return El("kbd", items...) }
func Time(items ...Item) Node     { return El("time", items...) }
func Dialog(items ...Item) Node   { return El("dialog", items...) }
func Details(items ...Item) Node  { return El("details", items...) }
func Summary(items ...Item) Node  { return El("summary", items...) }
func Progress(items ...Item) Node { return El("progress", items...) }
func Meter(items ...Item) Node    { return El("meter", items...) }
func Tfoot(items ...Item) Node    { return El("tfoot", items...) }
func Caption(items ...Item) Node  { return El("caption", items...) }

// Document-level elements, mainly for app.ServerConfig.Document. They render on
// the server only; the client never mounts outside #app. Browsers don't unescape
// <script> bodies, so pass inline code as ui.Script(ui.UnsafeHTML(js)), not ui.Text.
func Html(items ...Item) Node   { return El("html", items...) }
func Head(items ...Item) Node   { return El("head", items...) }
func Body(items ...Item) Node   { return El("body", items...) }
func Meta(items ...Item) Node   { return El("meta", items...) }
func Link(items ...Item) Node   { return El("link", items...) }
func Script(items ...Item) Node { return El("script", items...) }

// Attr sets an arbitrary HTML attribute. It panics if name is not a valid
// attribute name, is an inline event handler ("onclick"; use ui.On instead) or is
// srcdoc. Values of URL attributes (href, src, data, action, formaction,
// xlink:href) with a scheme that can run script, such as "javascript:", are
// replaced by BlockedURL.
func Attr(name, value string) Item {
	checkAttrName("ui.Attr", name)
	if isURLAttr(name) {
		value = sanitizeURL(value)
	}
	return attr(name, value)
}

// UnsafeAttr sets an attribute without Attr's safety rules: inline handlers,
// srcdoc and script URLs pass through as is. It is the attribute counterpart of
// UnsafeHTML; only pass trusted or sanitized values. The name must still be
// syntactically valid.
//
//	ui.El("iframe", ui.UnsafeAttr("srcdoc", sanitizedHTML))
func UnsafeAttr(name, value string) Item {
	checkAttrSyntax("ui.UnsafeAttr", name)
	return attr(name, value)
}

// attr sets an attribute whose name is a known-good constant.
func attr(name, value string) Item {
	return itemFunc(func(el *Element) {
		el.setAttr(name, value)
	})
}

// BoolAttr sets a boolean HTML attribute when on is true. It validates name like Attr.
func BoolAttr(name string, on bool) Item {
	checkAttrName("ui.BoolAttr", name)
	return boolAttr(name, on)
}

func boolAttr(name string, on bool) Item {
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

func ID(id string) Item          { return attr("id", id) }
func Href(url string) Item       { return attr("href", sanitizeURL(url)) }
func Src(url string) Item        { return attr("src", sanitizeURL(url)) }
func Alt(text string) Item       { return attr("alt", text) }
func Type(t string) Item         { return attr("type", t) }
func Name(n string) Item         { return attr("name", n) }
func Placeholder(p string) Item  { return attr("placeholder", p) }
func Title(t string) Item        { return attr("title", t) }
func Role(r string) Item         { return attr("role", r) }
func Style(css string) Item      { return attr("style", css) }
func Target(t string) Item       { return attr("target", t) }
func Rel(r string) Item          { return attr("rel", r) }
func Data(name, val string) Item { return Attr("data-"+name, val) }
func Aria(name, val string) Item { return Attr("aria-"+name, val) }
func Disabled(on bool) Item      { return boolAttr("disabled", on) }
func AutoFocus(on bool) Item     { return boolAttr("autofocus", on) }
func Required(on bool) Item      { return boolAttr("required", on) }
func Selected(on bool) Item      { return boolAttr("selected", on) }
func Lang(l string) Item         { return attr("lang", l) }
func Defer(on bool) Item         { return boolAttr("defer", on) }
func Async(on bool) Item         { return boolAttr("async", on) }
func Open(on bool) Item          { return boolAttr("open", on) }
func HtmlFor(id string) Item     { return attr("for", id) }
func AutoComplete(v string) Item { return attr("autocomplete", v) }
func Spellcheck(on bool) Item    { return attr("spellcheck", strconv.FormatBool(on)) }
func TabIndex(i int) Item        { return attr("tabindex", strconv.Itoa(i)) }
func ColSpan(n int) Item         { return attr("colspan", strconv.Itoa(n)) }
func RowSpan(n int) Item         { return attr("rowspan", strconv.Itoa(n)) }
func DateTime(v string) Item     { return attr("datetime", v) }

// Min, Max and Step take strings because inputs also accept dates and times
// (e.g. Min("2026-01-01")); use strconv or fmt for numbers.
func Min(v string) Item  { return attr("min", v) }
func Max(v string) Item  { return attr("max", v) }
func Step(v string) Item { return attr("step", v) }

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
