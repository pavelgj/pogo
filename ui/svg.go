package ui

// SVGNamespace is the XML namespace required by browsers for SVG DOM elements.
const SVGNamespace = "http://www.w3.org/2000/svg"

// ElNS creates an element in an explicit XML namespace (e.g. SVGNamespace).
// It panics if tag is not a valid element name.
func ElNS(ns, tag string, items ...Item) Node {
	checkTagName("ui.ElNS", tag)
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
func Defs(items ...Item) Node     { return ElNS(SVGNamespace, "defs", items...) }

// SvgText is the SVG <text> element (ui.Text is taken by text nodes).
func SvgText(items ...Item) Node { return ElNS(SVGNamespace, "text", items...) }

// Common SVG attributes.
func ViewBox(v string) Item             { return attr("viewBox", v) }
func D(v string) Item                   { return attr("d", v) }
func Fill(v string) Item                { return attr("fill", v) }
func Stroke(v string) Item              { return attr("stroke", v) }
func StrokeWidth(v string) Item         { return attr("stroke-width", v) }
func StrokeLinecap(v string) Item       { return attr("stroke-linecap", v) }
func StrokeLinejoin(v string) Item      { return attr("stroke-linejoin", v) }
func Width(v string) Item               { return attr("width", v) }
func Height(v string) Item              { return attr("height", v) }
func Cx(v string) Item                  { return attr("cx", v) }
func Cy(v string) Item                  { return attr("cy", v) }
func R(v string) Item                   { return attr("r", v) }
func X(v string) Item                   { return attr("x", v) }
func Y(v string) Item                   { return attr("y", v) }
func Rx(v string) Item                  { return attr("rx", v) }
func Ry(v string) Item                  { return attr("ry", v) }
func X1(v string) Item                  { return attr("x1", v) }
func Y1(v string) Item                  { return attr("y1", v) }
func X2(v string) Item                  { return attr("x2", v) }
func Y2(v string) Item                  { return attr("y2", v) }
func Points(v string) Item              { return attr("points", v) }
func Transform(v string) Item           { return attr("transform", v) }
func VectorEffect(v string) Item        { return attr("vector-effect", v) }
func PathLength(v string) Item          { return attr("pathLength", v) }
func StrokeDasharray(v string) Item     { return attr("stroke-dasharray", v) }
func PreserveAspectRatio(v string) Item { return attr("preserveAspectRatio", v) }
func TextAnchor(v string) Item          { return attr("text-anchor", v) }
