package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCopyHashedPublicSkipsDotfiles(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	for _, name := range []string{"styles.css", ".DS_Store", ".env", ".git/config", "icons/.hidden.svg", "icons/a.svg", ".well-known/security.txt"} {
		p := filepath.Join(src, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	assets := map[string]string{}
	if err := copyHashedPublic(src, dst, assets); err != nil {
		t.Fatal(err)
	}

	var got []string
	for orig := range assets {
		got = append(got, orig)
	}
	slices.Sort(got)
	want := []string{"/public/.well-known/security.txt", "/public/icons/a.svg", "/public/styles.css"}
	if !slices.Equal(got, want) {
		t.Fatalf("asset map keys = %v, want %v", got, want)
	}
	for _, name := range []string{".DS_Store", ".env", ".git", "icons/.hidden.svg"} {
		if _, err := os.Stat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Errorf("%s was copied to dist", name)
		}
	}
}
