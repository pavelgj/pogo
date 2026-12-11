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
