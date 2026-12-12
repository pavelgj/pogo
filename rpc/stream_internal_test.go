package rpc

import (
	"reflect"
	"testing"
)

// Runs natively and under GOOS=js GOARCH=wasm (both transports share the parser).
func TestSSEParserSplitReads(t *testing.T) {
	input := "data: {\"a\":1}\n\n" +
		": keepalive\n\n" +
		"data: x\r\ndata: y\r\n\r\n" +
		"event: foo\ndata:z\r\r" +
		"id: 1\ndata: tail" // no terminating blank line: discarded
	want := []string{`{"a":1}`, "x\ny", "z"}

	parse := func(parts ...string) []string {
		var p sseParser
		var got []string
		for _, part := range parts {
			if err := p.feed([]byte(part), func(data []byte) error {
				got = append(got, string(data))
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		return got
	}

	for i := 0; i <= len(input); i++ {
		if got := parse(input[:i], input[i:]); !reflect.DeepEqual(got, want) {
			t.Fatalf("split at %d (%q | %q): got %q, want %q", i, input[:i], input[i:], got, want)
		}
	}
	bytewise := make([]string, len(input))
	for i := range input {
		bytewise[i] = input[i : i+1]
	}
	if got := parse(bytewise...); !reflect.DeepEqual(got, want) {
		t.Fatalf("byte by byte: got %q, want %q", got, want)
	}
}

func TestStreamEventEncoding(t *testing.T) {
	var p sseParser
	var got []string
	ev, err := messageEvent(map[string]string{"text": "line1\nline2"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.feed(append(ev, errorEvent(409, "conflict")...), func(data []byte) error {
		got = append(got, string(data))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{`{"message":{"text":"line1\nline2"}}`, `{"error":{"status":409,"message":"conflict"}}`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
