package app_test

import (
	"net/url"
	"testing"

	"github.com/pavelgj/pogo/app"
)

func TestQueryBuilder(t *testing.T) {
	orig := app.ParseQuery("sort=cpu&page=3&tag=a&tag=b")
	got := orig.With("sort", "mem").Without("page").With("q", "a b&c=d/é").String()

	want := "?" + url.Values{"sort": {"mem"}, "tag": {"a", "b"}, "q": {"a b&c=d/é"}}.Encode()
	if got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if orig.Get("sort") != "cpu" || orig.Get("page") != "3" {
		t.Fatalf("With/Without mutated the original: %v", orig)
	}
	if rt := app.ParseQuery(got); rt.Get("q") != "a b&c=d/é" || len(rt["tag"]) != 2 {
		t.Fatalf("round trip = %v", rt)
	}
	if s := orig.Without("sort", "page", "tag").String(); s != "" {
		t.Fatalf("empty query String() = %q, want \"\"", s)
	}
	if s := app.Query(nil).With("x").String(); s != "" {
		t.Fatalf("With(key) and no values should remove the key, got %q", s)
	}
}
