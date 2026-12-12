package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCopyHashedPublicSkipsSymlinks(t *testing.T) {
	src, dst, outside := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "ok.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "key.txt"), []byte("hunter2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "key.txt"), filepath.Join(src, "key.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "dir")); err != nil {
		t.Fatal(err)
	}
	assets := map[string]string{}
	if err := copyHashedPublic(src, dst, assets); err != nil {
		t.Fatal(err)
	}
	if _, ok := assets["/public/ok.txt"]; !ok || len(assets) != 1 {
		t.Errorf("assets = %v, want only ok.txt", assets)
	}
	for _, name := range []string{"key.txt", "dir"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Errorf("%s was copied", name)
		}
	}
}

func TestCheckModulePath(t *testing.T) {
	for _, mod := range []string{"myapp", "github.com/me/my-app", "example.com/a_b/v2", "x~y"} {
		if err := checkModulePath(mod); err != nil {
			t.Errorf("checkModulePath(%q) = %v", mod, err)
		}
	}
	for _, mod := range []string{
		"",
		"evil\"\n\nreplace x => ../y",
		"a b",
		"/abs",
		"trailing/",
		"a//b",
		"a/../b",
		".hidden",
		"a/b.",
		`a\b`,
	} {
		if err := checkModulePath(mod); err == nil {
			t.Errorf("checkModulePath(%q) accepted", mod)
		}
	}
}
