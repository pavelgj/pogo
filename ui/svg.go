package ui

// SVGNamespace is the XML namespace required by browsers for SVG DOM elements.
const SVGNamespace = "http://www.w3.org/2000/svg"

// ElNS creates an element in an explicit XML namespace (e.g. SVGNamespace).
func ElNS(ns, tag string, items ...Item) Node {
	el := &Element{tag: tag, ns: ns}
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

// Common SVG element builders (rendered with SVGNamespace in browser DOM).
func Svg(items ...Item) Node      { return ElNS(SVGNamespace, "svg", items...) }
func G(items ...Item) Node        { return ElNS(SVGNamespace, "g", items...) }
func Path(items ...Item) Node     { return ElNS(SVGNamespace, "path", items...) }
func Circle(items ...Item) Node   { return ElNS(SVGNamespace, "circle", items...) }
func Rect(items ...Item) Node     { return ElNS(SVGNamespace, "rect", items...) }
func Line(items ...Item) Node     { return ElNS(SVGNamespace, "line", items...) }
func Polyline(items ...Item) Node { return ElNS(SVGNamespace, "polyline", items...) }
func Polygon(items ...Item) Node  { return ElNS(SVGNamespace, "polygon", items...) }

// Common SVG attributes.
func ViewBox(v string) Item        { return Attr("viewBox", v) }
func D(v string) Item              { return Attr("d", v) }
func Fill(v string) Item           { return Attr("fill", v) }
func Stroke(v string) Item         { return Attr("stroke", v) }
func StrokeWidth(v string) Item    { return Attr("stroke-width", v) }
func StrokeLinecap(v string) Item  { return Attr("stroke-linecap", v) }
func StrokeLinejoin(v string) Item { return Attr("stroke-linejoin", v) }
func Width(v string) Item          { return Attr("width", v) }
func Height(v string) Item         { return Attr("height", v) }
func Cx(v string) Item             { return Attr("cx", v) }
func Cy(v string) Item             { return Attr("cy", v) }
func R(v string) Item              { return Attr("r", v) }
func X(v string) Item              { return Attr("x", v) }
func Y(v string) Item              { return Attr("y", v) }
func Rx(v string) Item             { return Attr("rx", v) }
func Ry(v string) Item             { return Attr("ry", v) }
