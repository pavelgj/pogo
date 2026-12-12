package qs

import (
	"net/url"
	"testing"
)

func TestEscapeMatchesNetURL(t *testing.T) {
	for _, s := range []string{
		"", "plain", "a b", "a+b", "x=1&y=2", `{"path":"/tmp/a b"}`, "ünï/cödé", "~-._", "100%", "#frag?q",
	} {
		if got, want := Escape(s), url.QueryEscape(s); got != want {
			t.Errorf("Escape(%q) = %q, want %q", s, got, want)
		}
	}
}
