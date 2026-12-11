//go:build js && wasm

package wire

// Marshal encodes v to JSON with the built-in pure-Go codec (codec.go). Its
// output matches encoding/json for supported types, without pulling
// encoding/json into TinyGo/WASM bundles.
func Marshal(v any) ([]byte, error) {
	return encode(v)
}

// Unmarshal decodes JSON into dst with the built-in pure-Go codec, following
// encoding/json semantics (null zeroes pointers/slices/maps, type mismatches
// return errors, []byte is base64, int64 keeps full precision).
func Unmarshal(data []byte, dst any) error {
	return decode(data, dst)
}
