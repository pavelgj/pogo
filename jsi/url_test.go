package jsi

import "testing"

func TestCheckScriptURL(t *testing.T) {
	refused := []string{
		"",
		"  ",
		"javascript:alert(1)",
		" JaVa\tScript:alert(1)", // browsers drop tabs and leading whitespace
		"\x01java\nscript:alert(1)",
		"data:text/javascript,1",
		"DATA:text/javascript,1",
		"vbscript:x",
	}
	for _, u := range refused {
		if checkScriptURL(u) == nil {
			t.Errorf("checkScriptURL(%q) = nil, want error", u)
		}
	}
	allowed := []string{
		"/a.js",
		"lib.js",
		"./a:b",
		"lib.js?x=data:",
		"https://x/y.js",
		"//cdn.example/y.js",
		"blob:https://x/123",
		"file:///tmp/m.mjs",
	}
	for _, u := range allowed {
		if err := checkScriptURL(u); err != nil {
			t.Errorf("checkScriptURL(%q) = %v, want nil", u, err)
		}
	}
}
