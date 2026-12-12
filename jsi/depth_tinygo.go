//go:build js && wasm && tinygo

package jsi

// maxDepth bounds nesting in toJS so a Go map or slice that contains itself fails
// with a panic instead of overflowing the stack. TinyGo goroutines get a fixed 64KB
// stack by default and each level costs several hundred bytes, so the cap is much
// lower than with the Go compiler; it still leaves room for typical JS config trees.
const maxDepth = 32
