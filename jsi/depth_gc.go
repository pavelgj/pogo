//go:build js && wasm && !tinygo

package jsi

// maxDepth bounds nesting in toJS so a Go map or slice that contains itself fails
// with a panic instead of overflowing the stack (fatal in WASM).
const maxDepth = 1000
