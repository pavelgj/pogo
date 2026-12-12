package ui

import (
	"strconv"
	"strings"
)

// Element and attribute names are validated where they enter the tree (El, ElNS,
// Attr, BoolAttr) instead of at render time, so SSR and the DOM renderer can emit
// them as is. Invalid names are programming errors (usually a dynamic key), so they
// panic rather than render markup an attacker could shape. Built-in helpers such as
// Href or Class use constant names and skip the check via attr().

// validTagName accepts an ASCII letter followed by letters, digits, "-", "_", "."
// or ":". That covers HTML, SVG and custom elements ("my-widget").
func validTagName(tag string) bool {
	if tag == "" || !isASCIILetter(tag[0]) {
		return false
	}
	for i := 1; i < len(tag); i++ {
		if c := tag[i]; !isASCIILetter(c) && !isASCIIDigit(c) && c != '-' && c != '_' && c != '.' && c != ':' {
			return false
		}
	}
	return true
}

// validAttrName accepts the ASCII subset of XML names, which is what
// Element.setAttribute accepts in every browser, and can't break out of an SSR tag.
func validAttrName(name string) bool {
	if name == "" {
		return false
	}
	if c := name[0]; !isASCIILetter(c) && c != '_' && c != ':' {
		return false
	}
	for i := 1; i < len(name); i++ {
		if c := name[i]; !isASCIILetter(c) && !isASCIIDigit(c) && c != '-' && c != '_' && c != '.' && c != ':' {
			return false
		}
	}
	return true
}

func checkTagName(fn, tag string) {
	if !validTagName(tag) {
		panic("pogo: " + fn + ": invalid element name " + strconv.Quote(tag))
	}
}

// checkAttrName panics on invalid names, on inline event handler attributes
// ("onclick"), which would run strings as code, and on srcdoc, whose value is a
// same-origin HTML document. Use ui.On / ui.OnClick, or ui.UnsafeAttr for trusted markup.
func checkAttrName(fn, name string) {
	checkAttrSyntax(fn, name)
	if len(name) > 2 && lowerASCII(name[0]) == 'o' && lowerASCII(name[1]) == 'n' {
		panic("pogo: " + fn + "(" + strconv.Quote(name) + "): inline event handler attributes are not allowed; use ui.On(event, fn) or helpers like ui.OnClick")
	}
	if equalFoldASCII(name, "srcdoc") {
		panic("pogo: " + fn + "(\"srcdoc\"): srcdoc is raw HTML that runs with the page's origin; use ui.UnsafeAttr for trusted markup")
	}
}

// checkAttrSyntax panics on names that are not valid attribute names, the one check
// even ui.UnsafeAttr keeps: a malformed name could break out of the SSR tag.
func checkAttrSyntax(fn, name string) {
	if !validAttrName(name) {
		panic("pogo: " + fn + ": invalid attribute name " + strconv.Quote(name))
	}
}

// isURLAttr reports whether values of the named attribute are navigated to or
// loaded as URLs, so a "javascript:" value would run script. "data" is <object>'s
// resource URL (data-* attributes have longer names).
func isURLAttr(name string) bool {
	switch len(name) {
	case 3:
		return equalFoldASCII(name, "src")
	case 4:
		return equalFoldASCII(name, "href") || equalFoldASCII(name, "data")
	case 6:
		return equalFoldASCII(name, "action")
	case 10:
		return equalFoldASCII(name, "formaction") || equalFoldASCII(name, "xlink:href")
	}
	return false
}

// BlockedURL replaces URL attribute values (href, src, data, action, formaction,
// xlink:href) whose scheme can run script: javascript:, vbscript:, and data: URLs
// other than raster images, audio or video. It is inert and easy to spot in devtools.
const BlockedURL = "about:invalid#pogo-blocked-url"

// sanitizeURL returns raw unless its scheme can run script, in which case it
// returns BlockedURL.
func sanitizeURL(raw string) string {
	scheme, rest, ok := urlScheme(raw)
	if !ok {
		return raw
	}
	switch scheme {
	case "javascript", "vbscript":
		return BlockedURL
	case "data":
		if safeDataURL(rest) {
			return raw
		}
		return BlockedURL
	}
	return raw
}

// urlScheme extracts the lowercased scheme of raw the way browsers parse it:
// leading C0 controls and spaces are skipped and tabs/newlines anywhere are
// ignored. Only schemes of up to 10 bytes are reported, which is enough for the
// ones sanitizeURL cares about and avoids allocating.
func urlScheme(raw string) (scheme, rest string, ok bool) {
	var buf [10]byte
	n := 0
	i := 0
	for i < len(raw) && raw[i] <= ' ' {
		i++
	}
	for ; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '\t' || c == '\n' || c == '\r':
			continue
		case c == ':':
			if n == 0 {
				return "", "", false
			}
			return string(buf[:n]), raw[i+1:], true
		case isASCIILetter(c) || (n > 0 && (isASCIIDigit(c) || c == '+' || c == '-' || c == '.')):
			if n == len(buf) {
				return "", "", false
			}
			buf[n] = lowerASCII(c)
			n++
		default:
			return "", "", false
		}
	}
	return "", "", false
}

// safeDataURL allows data: URLs for raster images, audio and video (the same
// policy as Angular's sanitizer). SVG and HTML are excluded since they can carry
// script when opened as a document. The media type must be followed by ";" or ","
// (so a longer type can't pass on an allowed prefix) and the payload must follow.
func safeDataURL(rest string) bool {
	var buf [24]byte
	n := 0
	terminated := false
	i := 0
	for ; i < len(rest); i++ {
		c := rest[i]
		if c == '\t' || c == '\n' || c == '\r' || (n == 0 && c <= ' ') {
			continue
		}
		if c == ';' || c == ',' {
			terminated = true
			break
		}
		c = lowerASCII(c)
		if n == len(buf) || !isMediaTypeByte(c) {
			return false
		}
		buf[n] = c
		n++
	}
	if !terminated || strings.IndexByte(rest[i:], ',') < 0 {
		return false
	}
	switch mt := string(buf[:n]); mt {
	case "image/png", "image/gif", "image/jpeg", "image/jpg", "image/webp", "image/avif", "image/bmp", "image/x-icon", "image/vnd.microsoft.icon":
		return true
	default:
		if len(mt) <= 6 || (mt[:6] != "video/" && mt[:6] != "audio/") {
			return false
		}
		return strings.IndexByte(mt[6:], '/') < 0
	}
}

// isMediaTypeByte reports whether c (lowercased) may appear in a type/subtype token.
func isMediaTypeByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || isASCIIDigit(c) || c == '/' || c == '.' || c == '+' || c == '-' || c == '_'
}

func isASCIILetter(c byte) bool { return (c|0x20) >= 'a' && (c|0x20) <= 'z' }
func isASCIIDigit(c byte) bool  { return c >= '0' && c <= '9' }

func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func equalFoldASCII(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if lowerASCII(s[i]) != lower[i] {
			return false
		}
	}
	return true
}
