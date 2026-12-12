package ui

import (
	"strings"
	"testing"
)

func TestSanitizeURL(t *testing.T) {
	for raw, want := range map[string]string{
		"/todos?x=1":                     "/todos?x=1",
		"https://example.com/a:b":        "https://example.com/a:b",
		"mailto:a@example.com":           "mailto:a@example.com",
		"relative/path:with-colon":       "relative/path:with-colon",
		"#top":                           "#top",
		"javascript:alert(1)":            BlockedURL,
		"JaVaScRiPt:alert(1)":            BlockedURL,
		" \x01javascript:alert(1)":       BlockedURL,
		"java\tscr\nipt:alert(1)":        BlockedURL,
		"javascript://%0aalert(1)":       BlockedURL,
		"vbscript:msgbox(1)":             BlockedURL,
		"data:text/html,<script>":        BlockedURL,
		"data:image/svg+xml,<svg>":       BlockedURL,
		"data:image/png;base64,iVBOR":    "data:image/png;base64,iVBOR",
		"DATA:Image/JPEG;base64,/9j/":    "DATA:Image/JPEG;base64,/9j/",
		"data:video/mp4;base64,AAAA":     "data:video/mp4;base64,AAAA",
		"verylongschemename:whatever":    "verylongschemename:whatever",
		"javascript&#58;alert(1)":        "javascript&#58;alert(1)", // no scheme; SSR escapes the &
		"\x00\x1fjavascript:void(0)":     BlockedURL,
		"javascript\x00:alert(1)":        "javascript\x00:alert(1)", // NUL is not stripped inside, so no scheme
		"http://example.com/javascript:": "http://example.com/javascript:",
	} {
		if got := sanitizeURL(raw); got != want {
			t.Errorf("sanitizeURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestURLAttributesAreSanitized(t *testing.T) {
	html := RenderToString(Div(
		A(Href("javascript:alert(1)")),
		Img(Src(" javascript:alert(1)")),
		Form(Attr("action", "javascript:alert(1)")),
		Button(Attr("FormAction", "javascript:alert(1)")),
		A(Attr("href", "/ok")),
	))
	if strings.Contains(html, "javascript") {
		t.Errorf("script URL rendered: %s", html)
	}
	if !strings.Contains(html, `href="/ok"`) || strings.Count(html, BlockedURL) != 4 {
		t.Errorf("unexpected output: %s", html)
	}
}

func mustPanic(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		msg, _ := r.(string)
		if r == nil || !strings.Contains(msg, want) {
			t.Errorf("panic = %v, want it to contain %q", r, want)
		}
	}()
	fn()
}

func TestInvalidNamesPanic(t *testing.T) {
	mustPanic(t, `invalid attribute name "x=\"\" onload=\"alert(1)"`, func() { Attr(`x="" onload="alert(1)`, "1") })
	mustPanic(t, `invalid attribute name "data-x y"`, func() { Data("x y", "1") })
	mustPanic(t, `invalid attribute name "aria->"`, func() { Aria(">", "1") })
	mustPanic(t, `invalid attribute name "a/b"`, func() { BoolAttr("a/b", true) })
	mustPanic(t, `invalid attribute name ""`, func() { Attr("", "x") })
	mustPanic(t, `inline event handler`, func() { Attr("onload", "alert(1)") })
	mustPanic(t, `inline event handler`, func() { BoolAttr("OnClick", true) })
	mustPanic(t, `invalid element name "img src=x onerror=alert(1)"`, func() { El("img src=x onerror=alert(1)") })
	mustPanic(t, `invalid element name "svg>"`, func() { ElNS(SVGNamespace, "svg>") })
}

func TestValidNamesAccepted(t *testing.T) {
	html := RenderToString(El("my-widget",
		Attr("hx-post", "/x"), Attr("xml:lang", "en"), Attr("x-on:click", "go"), Attr("_hyperscript", "y"),
		Data("user-id", "7"), Aria("label", "hi"), BoolAttr("hidden", true),
	))
	want := `<my-widget _hyperscript="y" aria-label="hi" data-user-id="7" hidden hx-post="/x" x-on:click="go" xml:lang="en"></my-widget>`
	if html != want {
		t.Errorf("got  %s\nwant %s", html, want)
	}
}
