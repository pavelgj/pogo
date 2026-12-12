package shared

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/ui"
)

// The interop page must SSR cleanly: jsi hooks are inert on the server and all JS calls
// live in effects and handlers, which never run during SSR.
func TestInteropPageSSR(t *testing.T) {
	html := ui.RenderToString(ui.C(InteropPage, struct{}{}))
	for _, want := range []string{`data-testid="sparkline"`, `data-testid="format"`, "Click a point"} {
		if !strings.Contains(html, want) {
			t.Errorf("SSR output missing %q:\n%s", want, html)
		}
	}
}
