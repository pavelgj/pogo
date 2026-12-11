//go:build !(js && wasm)

package wire

import "encoding/json"

// Marshal encodes v to JSON using standard encoding/json on non-WASM targets.
func Marshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

// Unmarshal decodes JSON bytes into dst using standard encoding/json on non-WASM targets.
func Unmarshal(data []byte, dst any) error {
	return json.Unmarshal(data, dst)
}
