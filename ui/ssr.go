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
		if len(el.attrs) > 0 {
			keys := make([]string, 0, len(el.attrs))
			for k := range el.attrs {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v := el.attrs[k]
				if v == "" && boolAttrs[k] {
					if _, err := io.WriteString(w, " "+k); err != nil {
						return err
					}
					continue
				}
				if _, err := io.WriteString(w, ` `+k+`="`+html.EscapeString(v)+`"`); err != nil {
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
		for _, ch := range el.children {
			if err := renderSSR(w, ch, ctxValues); err != nil {
				return err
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
