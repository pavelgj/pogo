package ui

import "testing"

func TestValuesEqualSameSliceSkipsWalk(t *testing.T) {
	// Funcs make DeepEqual false for distinct slices, so only the
	// same-backing-array fast path can report equality here.
	s := []func(){func() {}}
	if !valuesEqual(s, s) {
		t.Fatal("same slice should be equal")
	}
	if valuesEqual(s, []func(){s[0]}) {
		t.Fatal("distinct slices of funcs should differ (DeepEqual)")
	}
	if valuesEqual(s, s[:0]) {
		t.Fatal("same array, different length should differ")
	}
	rows := []string{"a", "b"}
	if !valuesEqual(rows, []string{"a", "b"}) {
		t.Fatal("equal contents should still compare equal")
	}
}

func TestValuesEqualInterfaceHoldingSlice(t *testing.T) {
	// The static types are comparable, but == would panic on the slice inside.
	type box struct{ M any }
	if !valuesEqual(box{[]int{1}}, box{[]int{1}}) {
		t.Fatal("equal contents should compare equal")
	}
	if valuesEqual(box{[]int{1}}, box{[]int{2}}) {
		t.Fatal("different contents should differ")
	}
	if !valuesEqual([2]any{1, map[string]int{"a": 1}}, [2]any{1, map[string]int{"a": 1}}) {
		t.Fatal("arrays of interfaces holding maps should compare by content")
	}
	if !valuesEqual(box{"x"}, box{"x"}) || valuesEqual(box{"x"}, box{"y"}) {
		t.Fatal("comparable contents should still use ==")
	}
}

func TestHotkeyMatching(t *testing.T) {
	key := func(k string, mods ...string) Event {
		e := Event{Type: "keydown", Key: k}
		for _, m := range mods {
			switch m {
			case "ctrl":
				e.CtrlKey = true
			case "meta":
				e.MetaKey = true
			case "alt":
				e.AltKey = true
			case "shift":
				e.ShiftKey = true
			case "editable":
				e.TargetEditable = true
			}
		}
		return e
	}
	for _, tc := range []struct {
		combo string
		evt   Event
		apple bool
		want  bool
	}{
		{"mod+k", key("k", "ctrl"), false, true},
		{"mod+k", key("k", "meta"), false, false},
		{"mod+k", key("k", "meta"), true, true},
		{"mod+k", key("k", "ctrl"), true, false},
		{"mod+k", key("K", "ctrl", "shift"), false, false},
		{"mod+shift+k", key("K", "ctrl", "shift"), false, true},
		{"mod+k", key("k", "ctrl", "editable"), false, true},
		{"/", key("/"), false, true},
		{"/", key("/", "editable"), false, false},
		{"/", key("/", "ctrl"), false, false},
		{"?", key("?", "shift"), false, true},
		{"esc", key("Escape"), false, true},
		{"escape", key("Escape", "editable"), false, false},
		{"g", key("G", "shift"), false, false},
		{"space", key(" "), false, true},
		{"ctrl++", key("+", "ctrl"), false, true},
		{"alt+down", key("ArrowDown", "alt"), false, true},
	} {
		if got := parseHotkey(tc.combo).matches(tc.evt, tc.apple); got != tc.want {
			t.Errorf("%q apple=%v on %+v = %v, want %v", tc.combo, tc.apple, tc.evt, got, tc.want)
		}
	}
}
