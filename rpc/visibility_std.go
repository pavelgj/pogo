//go:build !(js && wasm)

package rpc

import "github.com/pavelgj/pogo/ui"

// usePageVisible: outside the browser (SSR, native tests) the page is always visible.
func usePageVisible(*ui.Ctx) bool { return true }
