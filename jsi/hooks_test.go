package jsi

import (
	"strings"
	"testing"
)

// The registry hands a shared tag to every caller of a src; a caller pinning an
// Integrity the tag wasn't created with must not be told the script is verified.
func TestScriptRegistryIntegrity(t *testing.T) {
	const src = "https://cdn.example/lib.js"
	r := &scriptRegistry{entries: map[string]*scriptEntry{
		src: {state: scriptState{src: src, loaded: true}},
	}}
	pinned := ScriptOptions{Integrity: "sha384-abc"}

	var got scriptState
	r.load(src, pinned, func(st scriptState) { got = st })
	if got.loaded || got.err == nil || !strings.Contains(got.err.Error(), "without integrity") {
		t.Errorf("pinned caller on an unpinned tag: %+v", got)
	}
	if st := r.peek(src, pinned); st.err == nil {
		t.Errorf("peek for a pinned caller: %+v, want error", st)
	}

	// Callers without Integrity take the tag as is.
	got = scriptState{}
	r.load(src, ScriptOptions{}, func(st scriptState) { got = st })
	if !got.loaded || got.err != nil {
		t.Errorf("unpinned caller: %+v", got)
	}

	// A pinned tag satisfies the same pin and rejects a different one.
	r.entries[src].integrity = "sha384-abc"
	if st := r.peek(src, pinned); !st.loaded || st.err != nil {
		t.Errorf("same pin: %+v", st)
	}
	if st := r.peek(src, ScriptOptions{Integrity: "sha384-other"}); st.err == nil || !strings.Contains(st.err.Error(), `"sha384-abc"`) {
		t.Errorf("different pin: %+v", st)
	}
}
