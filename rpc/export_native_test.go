//go:build !(js && wasm)

package rpc

import "time"

// SetStreamKeepalive shortens the SSE keepalive interval for a test.
func SetStreamKeepalive(d time.Duration) (restore func()) {
	prev := streamKeepalive
	streamKeepalive = d
	return func() { streamKeepalive = prev }
}
