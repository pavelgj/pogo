//go:build !(js && wasm)

package app

import "testing"

func TestIsLocalPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/":                   true,
		"/a/b?x=1&y=/z":       true,
		"/a%2F..%2Fb":         true,
		"":                    false,
		"a":                   false,
		"//evil.example":      false,
		`/\evil.example`:      false,
		`/a\b`:                false,
		"/\t/evil.example":    false,
		"/\n/evil.example":    false,
		"https://e.example/":  false,
		"javascript:alert(1)": false,
	} {
		if got := isLocalPath(p); got != want {
			t.Errorf("isLocalPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestHiddenPublicPathBackslash(t *testing.T) {
	for _, p := range []string{`/public/.env`, `/public/sub\.env`, `/public\.git\config`} {
		if !hiddenPublicPath(p) {
			t.Errorf("hiddenPublicPath(%q) = false", p)
		}
	}
	if hiddenPublicPath(`/public/.well-known\x.txt`) {
		t.Error(".well-known should stay visible")
	}
}
