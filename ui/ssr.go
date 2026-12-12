package ui

import (
	"bytes"
	"html"
	"io"
	"sort"
	"strings"
)

var voidElements = map[string]bool{
	"area":   true,
	"base":   true,
	"br":     true,
	"col":    true,
	"embed":  true,
	"hr":     true,
	"img":    true,
	"input":  true,
	"link":   true,
	"meta":   true,
	"param":  true,
	"source": true,
	"track":  true,
	"wbr":    true,
}

var boolAttrs = map[string]bool{
	"async":     true,
	"autofocus": true,
	"defer":     true,
	"checked":   true,
	"disabled":  true,
	"hidden":    true,
	"multiple":  true,
	"readonly":  true,
	"required":  true,
	"selected":  true,
}

// RenderToString renders a Node tree to an HTML string on the server (SSR).
// Components run with their initial state and UseEffect hooks are skipped.
func RenderToString(n Node) string {
	var buf bytes.Buffer
	_ = RenderTo(&buf, n)
	return buf.String()
}

// RenderTo writes the SSR HTML representation of n to w.
func RenderTo(w io.Writer, n Node) error {
	return renderSSR(w, n, nil, nil)
}

// selectValue is non-nil inside a <select> that has ui.Value: matching <option>
// descendants get a selected attribute, since HTML has no select value attribute.
func renderSSR(w io.Writer, n Node, ctxValues map[uint64]any, selectValue *string) error {
	switch n.kind {
	case KindEmpty:
		return nil

	case KindText:
		_, err := io.WriteString(w, html.EscapeString(n.text))
		return err

	case KindElement:
		el := n.el
		if _, err := io.WriteString(w, "<"+el.tag); err != nil {
			return err
		}
		// <textarea> and <select> have no value attribute in HTML: textarea
		// renders it as text content, select marks the matching <option>.
		attrs := el.attrs
		var formValue string
		hasFormValue := false
		if el.tag == "textarea" || el.tag == "select" {
			if v, ok := el.getAttr("value"); ok {
				formValue, hasFormValue = v, true
				attrs = withoutAttr(attrs, "value")
			}
		}
		if el.tag == "option" && selectValue != nil && optionValue(el) == *selectValue {
			if _, ok := el.getAttr("selected"); !ok {
				attrs = append(attrs[:len(attrs):len(attrs)], attrKV{name: "selected"})
			}
		}
		if err := writeSSRAttrs(w, attrs); err != nil {
			return err
		}
		if _, err := io.WriteString(w, ">"); err != nil {
			return err
		}
		if voidElements[el.tag] {
			return nil
		}
		childSelect := selectValue
		if el.tag == "select" {
			childSelect = nil
			if hasFormValue {
				childSelect = &formValue
			}
		}
		switch {
		case el.hasRaw:
			if _, err := io.WriteString(w, el.rawHTML); err != nil {
				return err
			}
		case el.tag == "textarea" && hasFormValue:
			// The HTML parser drops one leading newline inside <textarea>.
			if strings.HasPrefix(formValue, "\n") {
				formValue = "\n" + formValue
			}
			if _, err := io.WriteString(w, html.EscapeString(formValue)); err != nil {
				return err
			}
		default:
			for _, ch := range el.children {
				if err := renderSSR(w, ch, ctxValues, childSelect); err != nil {
					return err
				}
			}
		}
		_, err := io.WriteString(w, "</"+el.tag+">")
		return err

	case KindFragment:
		for _, ch := range n.children {
			if err := renderSSR(w, ch, ctxValues, selectValue); err != nil {
				return err
			}
		}
		return nil

	case KindContextProvider:
		nextCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		for _, ch := range n.provider.children {
			if err := renderSSR(w, ch, nextCtx, selectValue); err != nil {
				return err
			}
		}
		return nil

	case KindErrorBoundary:
		// Buffer boundary children so a panic mid-render doesn't leak partial HTML.
		var sub bytes.Buffer
		var caught any
		func() {
			defer func() {
				if r := recover(); r != nil {
					caught = r
				}
			}()
			for _, ch := range n.boundary.children {
				if err := renderSSR(&sub, ch, ctxValues, selectValue); err != nil {
					panic(err)
				}
			}
		}()
		if caught != nil {
			if n.boundary.fallback != nil {
				return renderSSR(w, n.boundary.fallback(caught), ctxValues, selectValue)
			}
			return nil
		}
		_, err := w.Write(sub.Bytes())
		return err

	case KindComponent:
		ctx := &Ctx{
			ssr:       true,
			ctxValues: ctxValues,
		}
		rendered := n.comp.render(ctx)
		return renderSSR(w, rendered, ctxValues, selectValue)
	}
	return nil
}

// writeSSRAttrs writes attributes in name order so SSR output is deterministic.
func writeSSRAttrs(w io.Writer, attrs []attrKV) error {
	switch len(attrs) {
	case 0:
		return nil
	case 1:
		return writeSSRAttr(w, attrs[0])
	case 2:
		a, b := attrs[0], attrs[1]
		if a.name > b.name {
			a, b = b, a
		}
		if err := writeSSRAttr(w, a); err != nil {
			return err
		}
		return writeSSRAttr(w, b)
	}
	sorted := make([]attrKV, len(attrs))
	copy(sorted, attrs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
	for _, a := range sorted {
		if err := writeSSRAttr(w, a); err != nil {
			return err
		}
	}
	return nil
}

func withoutAttr(attrs []attrKV, name string) []attrKV {
	out := make([]attrKV, 0, len(attrs))
	for _, a := range attrs {
		if a.name != name {
			out = append(out, a)
		}
	}
	return out
}

// optionValue mirrors HTMLOptionElement.value: the value attribute, or the
// option's text when absent.
func optionValue(el *Element) string {
	if v, ok := el.getAttr("value"); ok {
		return v
	}
	var sb strings.Builder
	for _, ch := range el.children {
		if ch.kind == KindText {
			sb.WriteString(ch.text)
		}
	}
	return strings.TrimSpace(sb.String())
}

func writeSSRAttr(w io.Writer, a attrKV) error {
	if a.value == "" && boolAttrs[a.name] {
		_, err := io.WriteString(w, " "+a.name)
		return err
	}
	_, err := io.WriteString(w, ` `+a.name+`="`+html.EscapeString(a.value)+`"`)
	return err
}
