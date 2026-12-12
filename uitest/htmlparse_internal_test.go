package uitest

import (
	"strings"
	"testing"
	"time"
)

func TestParseSSRHTMLMalformedTagsTerminate(t *testing.T) {
	cases := map[string]string{
		`<div / class="x">hi</div>`:  `<div class="x">hi</div>`,
		`<div class="x" / >hi</div>`: `<div class="x">hi</div>`,
		`<div a/b>hi</div>`:          `<div a="" b="">hi</div>`,
		`<br / >`:                    `<br>`,
		`<div ///>`:                  `<div>`,
		`<div /`:                     `<div>`,
	}
	for src, want := range cases {
		done := make(chan string, 1)
		go func() {
			root := &memNode{tag: "root", attrs: map[string]string{}, props: map[string]any{}}
			parseSSRHTML(root, src)
			var b strings.Builder
			for _, c := range root.children {
				c.outerHTML(&b)
			}
			done <- b.String()
		}()
		select {
		case got := <-done:
			if !strings.HasPrefix(got, want) {
				t.Errorf("parse %q = %q, want prefix %q", src, got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("parse %q did not terminate", src)
		}
	}
}
