package ui

import "github.com/pavelgj/pogo/internal/docattr"

func init() {
	docattr.Override = func(names, values []string, done func(prior []*string) (string, string)) any {
		items := make([]Item, len(names))
		for i, name := range names {
			items[i] = Attr(name, values[i]) // validate and sanitize now, like a direct call
		}
		return itemFunc(func(el *Element) {
			prior := make([]*string, len(names))
			for i, name := range names {
				if v, ok := el.getAttr(name); ok {
					prior[i] = &v
				}
				items[i].applyTo(el)
			}
			if name, value := done(prior); name != "" {
				el.setAttr(name, value)
			}
		})
	}
}
