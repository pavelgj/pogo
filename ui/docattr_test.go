package ui

import (
	"fmt"
	"testing"

	"github.com/pavelgj/pogo/internal/docattr"
)

// The override item reports what each attribute held before it (nil when
// unset), replaces rather than merges, and sanitizes like ui.Attr.
func TestDocAttrOverride(t *testing.T) {
	var got []*string
	item := docattr.Override(
		[]string{"class", "data-page", "href"},
		[]string{"page", "lab", "javascript:alert(1)"},
		func(prior []*string) (string, string) {
			got = prior
			return "data-base", "recorded"
		},
	).(Item)

	html := RenderToString(A(Class("doc"), Href("/home"), item))
	want := fmt.Sprintf(`<a class="page" data-base="recorded" data-page="lab" href="%s"></a>`, BlockedURL)
	if html != want {
		t.Errorf("render:\n got %s\nwant %s", html, want)
	}
	if len(got) != 3 || got[0] == nil || *got[0] != "doc" || got[1] != nil || got[2] == nil || *got[2] != "/home" {
		t.Errorf("prior = %v", got)
	}
}
