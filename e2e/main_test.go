// Package e2e runs pogo end to end: real `pogo build` / `pogo dev` processes, real
// servers and a headless Chrome. See README.md.
package e2e

import (
	"strings"
	"testing"

	"github.com/pavelgj/pogo/e2e/harness"
)

func TestMain(m *testing.M) { harness.Main(m) }

// tid returns a CSS selector for a data-testid.
func tid(id string) string { return `[data-testid="` + id + `"]` }

func containsAll(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
