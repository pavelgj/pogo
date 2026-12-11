package wire

// RawMessage holds a raw JSON payload, analogous to encoding/json.RawMessage,
// without forcing WASM builds to import encoding/json.
type RawMessage []byte

// MarshalJSON returns m as its own JSON encoding (for stdlib encoding/json compatibility).
func (m RawMessage) MarshalJSON() ([]byte, error) {
	if len(m) == 0 {
		return []byte("null"), nil
	}
	return m, nil
}

// UnmarshalJSON copies data into *m (for stdlib encoding/json compatibility).
func (m *RawMessage) UnmarshalJSON(data []byte) error {
	*m = append((*m)[:0], data...)
	return nil
}
