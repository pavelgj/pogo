package ui

import (
	"bytes"
	"html"
	"io"
	"sort"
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
	"autofocus": true,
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
	return renderSSR(w, n, nil)
}

func renderSSR(w io.Writer, n Node, ctxValues map[uint64]any) error {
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
		if len(el.attrs) == 1 {
			if err := writeSSRAttr(w, el.attrs[0]); err != nil {
				return err
			}
		} else if len(el.attrs) == 2 {
			a, b := el.attrs[0], el.attrs[1]
			if a.name > b.name {
				a, b = b, a
			}
			if err := writeSSRAttr(w, a); err != nil {
				return err
			}
			if err := writeSSRAttr(w, b); err != nil {
				return err
			}
		} else if len(el.attrs) > 2 {
			sorted := make([]attrKV, len(el.attrs))
			copy(sorted, el.attrs)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
			for _, a := range sorted {
				if err := writeSSRAttr(w, a); err != nil {
					return err
				}
			}
		}
		if _, err := io.WriteString(w, ">"); err != nil {
			return err
		}
		if voidElements[el.tag] {
			return nil
		}
		if el.hasRaw {
			if _, err := io.WriteString(w, el.rawHTML); err != nil {
				return err
			}
		} else {
			for _, ch := range el.children {
				if err := renderSSR(w, ch, ctxValues); err != nil {
					return err
				}
			}
		}
		_, err := io.WriteString(w, "</"+el.tag+">")
		return err

	case KindFragment:
		for _, ch := range n.children {
			if err := renderSSR(w, ch, ctxValues); err != nil {
				return err
			}
		}
		return nil

	case KindContextProvider:
		nextCtx := deriveCtxValues(ctxValues, n.provider.id, n.provider.value)
		for _, ch := range n.provider.children {
			if err := renderSSR(w, ch, nextCtx); err != nil {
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
				if err := renderSSR(&sub, ch, ctxValues); err != nil {
					panic(err)
				}
			}
		}()
		if caught != nil {
			if n.boundary.fallback != nil {
				return renderSSR(w, n.boundary.fallback(caught), ctxValues)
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
		return renderSSR(w, rendered, ctxValues)
	}
	return nil
}

func writeSSRAttr(w io.Writer, a attrKV) error {
	if a.value == "" && boolAttrs[a.name] {
		_, err := io.WriteString(w, " "+a.name)
		return err
	}
	_, err := io.WriteString(w, ` `+a.name+`="`+html.EscapeString(a.value)+`"`)
	return err
}
