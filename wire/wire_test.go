package wire_test

import (
	"testing"
	"time"

	"github.com/pavelgj/pogo/wire"
)

type embeddedMeta struct {
	ID string `json:"id"`
}

type sampleRecord struct {
	embeddedMeta
	Title     string          `json:"title"`
	Count     int             `json:"count,omitempty"`
	Tags      []string        `json:"tags"`
	CreatedAt time.Time       `json:"createdAt"`
	Extra     wire.RawMessage `json:"extra"`
}

func TestMarshalUnmarshalRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 11, 17, 0, 0, 0, time.UTC)
	in := sampleRecord{
		embeddedMeta: embeddedMeta{ID: "rec-1"},
		Title:        "Hello",
		Count:        42,
		Tags:         []string{"go", "wasm"},
		CreatedAt:    ts,
		Extra:        wire.RawMessage(`{"ok":true}`),
	}

	raw, err := wire.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var out sampleRecord
	if err := wire.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if out.ID != in.ID || out.Title != in.Title || out.Count != in.Count {
		t.Fatalf("mismatch: got %+v, want %+v", out, in)
	}
	if !out.CreatedAt.Equal(in.CreatedAt) {
		t.Fatalf("time mismatch: got %v, want %v", out.CreatedAt, in.CreatedAt)
	}
	if len(out.Tags) != 2 || out.Tags[0] != "go" || out.Tags[1] != "wasm" {
		t.Fatalf("tags mismatch: %v", out.Tags)
	}
	if string(out.Extra) != `{"ok":true}` {
		t.Fatalf("raw extra mismatch: %s", string(out.Extra))
	}
}

// The cases below pin encoding/json behavior that the js/wasm codec must
// match. They run natively and under GOOS=js GOARCH=wasm.

func TestBytesAreBase64(t *testing.T) {
	type payload struct {
		Data []byte `json:"data"`
	}
	raw, err := wire.Marshal(payload{Data: []byte("hi")})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"data":"aGk="}` {
		t.Fatalf("got %s", raw)
	}
	var out payload
	if err := wire.Unmarshal([]byte(`{"data":"aGVsbG8tYnl0ZXM="}`), &out); err != nil {
		t.Fatal(err)
	}
	if string(out.Data) != "hello-bytes" {
		t.Fatalf("got %q", out.Data)
	}
}

func TestNullZeroesReferences(t *testing.T) {
	type target struct {
		Tags   []string       `json:"tags"`
		Labels map[string]int `json:"labels"`
		Note   *string        `json:"note"`
	}
	prev := "existing"
	dst := target{Tags: []string{"old"}, Labels: map[string]int{"a": 1}, Note: &prev}
	if err := wire.Unmarshal([]byte(`{"tags":null,"labels":null,"note":null}`), &dst); err != nil {
		t.Fatal(err)
	}
	if dst.Tags != nil || dst.Labels != nil || dst.Note != nil {
		t.Fatalf("expected nils, got %+v", dst)
	}
}

func TestLargeIntsAndStringTag(t *testing.T) {
	type ids struct {
		Big  int64  `json:"big"`
		UBig uint64 `json:"ubig"`
		ID   int64  `json:"id,string"`
	}
	in := ids{Big: 1234567890123456789, UBig: 18446744073709551615, ID: 99}
	raw, err := wire.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"big":1234567890123456789,"ubig":18446744073709551615,"id":"99"}` {
		t.Fatalf("got %s", raw)
	}
	var out ids
	if err := wire.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("got %+v, want %+v", out, in)
	}
}

func TestTypeMismatchErrors(t *testing.T) {
	var st struct {
		N int    `json:"n"`
		B bool   `json:"b"`
		S string `json:"s"`
	}
	for _, in := range []string{`{"n":"oops"}`, `{"b":123}`, `{"s":true}`, `{"n":1.5}`} {
		if err := wire.Unmarshal([]byte(in), &st); err == nil {
			t.Errorf("%s: expected error", in)
		}
	}
}

func TestOmitEmptyEmptyCollections(t *testing.T) {
	type v struct {
		S []string       `json:"s,omitempty"`
		M map[string]int `json:"m,omitempty"`
		T time.Time      `json:"t,omitzero"`
	}
	raw, err := wire.Marshal(v{S: []string{}, M: map[string]int{}})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{}` {
		t.Fatalf("got %s", raw)
	}
}
