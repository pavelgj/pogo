// Package docattr lets package app build an attribute item that sees the
// element's existing attributes, without adding public API to package ui.
package docattr

// Override is set by package ui. It returns a ui.Item (typed any to avoid an
// import cycle) that sets each names[i] to values[i] like ui.Attr, then calls
// done with the values they replaced (nil where absent). If done returns a
// non-empty name, that attribute is set too.
var Override func(names, values []string, done func(prior []*string) (name, value string)) any
