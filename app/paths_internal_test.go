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
		`/search?q=C:\Users`:  true,
		`/a#x\y`:              true,
		"/a?q=\t":             false,
	} {
		if got := isLocalPath(p); got != want {
			t.Errorf("isLocalPath(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestCanonicalPagePath(t *testing.T) {
	for in, want := range map[string]string{
		"/":                "",
		"/vault":           "",
		"/vault/":          "/vault",
		"/vault///":        "/vault",
		"/a/b/":            "/a/b",
		"///":              "/",
		"//evil.example/":  "/evil.example",
		"/files/a%2F/":     "/files/a%2F",
		"/q/?x=1":          "", // query is passed separately
		"/x%2F..%2Fadmin/": "/x%2F..%2Fadmin",
	} {
		got, ok := canonicalPagePath(in, "")
		if got != want || ok != (want != "") {
			t.Errorf("canonicalPagePath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if got, _ := canonicalPagePath("/vault/", "next=%2F"); got != "/vault?next=%2F" {
		t.Errorf("query not kept: %q", got)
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

func TestAllInterfaces(t *testing.T) {
	for addr, want := range map[string]bool{
		":3000":          true,
		"0.0.0.0:3000":   true,
		"[::]:3000":      true,
		"127.0.0.1:3000": false,
		"localhost:3000": false,
		"[::1]:3000":     false,
		"bad":            false,
	} {
		if got := allInterfaces(addr); got != want {
			t.Errorf("allInterfaces(%q) = %v, want %v", addr, got, want)
		}
	}
}
