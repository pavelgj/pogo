package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckClientDepsReportsShortestChain(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27\n",
		"cmd/client/main.go": `package main

import "example.com/app/shared"

func main() { _ = shared.Valid("x") }
`,
		"shared/shared.go": `package shared

import "example.com/app/thirdparty/validate"

func Valid(s string) bool { return validate.Email(s) }
`,
		"thirdparty/validate/validate.go": `package validate

import (
	"net/url"
	"regexp"
)

var re = regexp.MustCompile("^.+@.+$")

func Email(s string) bool { _, _ = url.Parse(s); return re.MatchString(s) }
`,
	})

	warnings, err := checkClientDeps(dir, "./cmd/client")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, w := range warnings {
		got[w.Pkg] = w.Chain
	}
	wantChain := []string{"example.com/app/cmd/client", "example.com/app/shared", "example.com/app/thirdparty/validate", "regexp"}
	if !slices.Equal(got["regexp"], wantChain) {
		t.Errorf("regexp chain = %v, want %v", got["regexp"], wantChain)
	}
	if _, ok := got["net/url"]; !ok {
		t.Errorf("net/url not reported; got %v", got)
	}
	if len(warnings) != 2 {
		t.Errorf("got %d warnings, want 2: %v", len(warnings), got)
	}
}

func TestCheckClientDepsClean(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":             "module example.com/app\n\ngo 1.27\n",
		"cmd/client/main.go": "package main\n\nimport \"strings\"\n\nfunc main() { _ = strings.ToUpper(\"x\") }\n",
	})
	warnings, err := checkClientDeps(dir, "./cmd/client")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"250KB": 250 << 10, "1.5MB": 3 << 19, "4096": 4096, "100 kb": 100 << 10, "10B": 10} {
		got, err := parseSize(in)
		if err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "-5KB", "KB"} {
		if _, err := parseSize(bad); err == nil {
			t.Errorf("parseSize(%q) succeeded, want error", bad)
		}
	}
}
