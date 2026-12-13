package uitest

import (
	"html"
	"strings"

	"github.com/pavelgj/pogo/ui"
)

// parseSSRHTML parses SSR-generated HTML into memNode children under container,
// allowing uitest.Hydrate to exercise real SSR-to-DOM hydration in pure Go.
func parseSSRHTML(container *memNode, src string) {
	stack := []*memNode{container}
	i := 0
	n := len(src)

	for i < n {
		if src[i] != '<' {
			start := i
			for i < n && src[i] != '<' {
				i++
			}
			txt := html.UnescapeString(src[start:i])
			appendChild(stack[len(stack)-1], &memNode{text: txt})
			continue
		}

		// Closing tag: </tag>
		if i+1 < n && src[i+1] == '/' {
			end := strings.IndexByte(src[i:], '>')
			if end < 0 {
				break
			}
			tag := strings.ToLower(strings.TrimSpace(src[i+2 : i+end]))
			i += end + 1
			for len(stack) > 1 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if strings.EqualFold(top.tag, tag) {
					break
				}
			}
			continue
		}

		// Comment: <!-- ... -->
		if strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}

		// Opening tag: <tag attr="val" ...>
		i++ // skip '<'
		tagStart := i
		for i < n && src[i] != '>' && src[i] != '/' && !isSpace(src[i]) {
			i++
		}
		parent := stack[len(stack)-1]
		rawTag := src[tagStart:i]
		tag := strings.ToLower(rawTag)
		ns := ""
		// SVG children keep their case (linearGradient, foreignObject) to match ui.SVG* tags.
		// foreignObject children are HTML again, as in the browser.
		if (parent.ns == ui.SVGNamespace && !strings.EqualFold(parent.tag, "foreignObject")) || tag == "svg" {
			ns = ui.SVGNamespace
			if tag != "svg" {
				tag = rawTag
			}
		}
		el := &memNode{
			tag:       tag,
			ns:        ns,
			attrs:     make(map[string]string),
			props:     make(map[string]any),
			listeners: make(map[string][]listenerEntry),
		}

		selfClosing := false
		for i < n {
			for i < n && isSpace(src[i]) {
				i++
			}
			if i >= n {
				break
			}
			if src[i] == '>' {
				i++
				break
			}
			if src[i] == '/' && i+1 < n && src[i+1] == '>' {
				selfClosing = true
				i += 2
				break
			}
			if src[i] == '/' {
				// Stray '/' inside a tag (`<div / class="x">`): browsers
				// ignore it, and not consuming it here would loop forever.
				i++
				continue
			}

			nameStart := i
			for i < n && src[i] != '=' && src[i] != '>' && src[i] != '/' && !isSpace(src[i]) {
				i++
			}
			// SVG attributes are case-sensitive (viewBox); HTML ones fold to lowercase.
			attrName := src[nameStart:i]
			if ns != ui.SVGNamespace {
				attrName = strings.ToLower(attrName)
			}
			for i < n && isSpace(src[i]) {
				i++
			}
			attrVal := ""
			if i < n && src[i] == '=' {
				i++
				for i < n && isSpace(src[i]) {
					i++
				}
				if i < n && (src[i] == '"' || src[i] == '\'') {
					quote := src[i]
					i++
					valStart := i
					for i < n && src[i] != quote {
						i++
					}
					attrVal = html.UnescapeString(src[valStart:i])
					if i < n {
						i++
					}
				} else {
					valStart := i
					for i < n && !isSpace(src[i]) && src[i] != '>' {
						i++
					}
					attrVal = html.UnescapeString(src[valStart:i])
				}
			}
			if attrName != "" {
				el.attrs[attrName] = attrVal
				if attrName == "value" {
					el.props["value"] = attrVal
				}
				if attrName == "checked" {
					el.props["checked"] = true
				}
			}
		}

		if tag == "option" {
			if _, sel := el.attrs["selected"]; sel {
				markSelected(stack, el)
			}
		}

		appendChild(parent, el)
		if selfClosing || isVoidTag(tag) {
			continue
		}
		if tag == "textarea" {
			// RCDATA: content is text up to </textarea>, and becomes the value.
			end := strings.Index(strings.ToLower(src[i:]), "</textarea")
			if end < 0 {
				end = n - i
			}
			txt := html.UnescapeString(src[i : i+end])
			txt = strings.TrimPrefix(txt, "\n")
			el.props["value"] = txt
			if txt != "" {
				appendChild(el, &memNode{text: txt})
			}
			i += end
			if close := strings.IndexByte(src[i:], '>'); close >= 0 {
				i += close + 1
			}
			continue
		}
		stack = append(stack, el)
	}
}

// markSelected sets the enclosing <select>'s value from a selected <option>.
func markSelected(stack []*memNode, opt *memNode) {
	val, ok := opt.attrs["value"]
	if !ok {
		return // text-valued options are resolved after hydration via SetProp
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].tag == "select" {
			stack[i].props["value"] = val
			return
		}
	}
}

func appendChild(parent, child *memNode) {
	child.parent = parent
	parent.children = append(parent.children, child)
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}
