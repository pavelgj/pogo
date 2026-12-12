package harness

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// CopyApp copies an app dir (relative to the e2e module, like Start) into a temp dir
// so a test can edit it, and gives the copy its own go.mod pointing at this checkout.
// The copy keeps its import paths: its module path is the original's
// (github.com/pavelgj/pogo/e2e/<name>), so the app must not import other e2e packages.
func CopyApp(t testing.TB, dir string) string {
	t.Helper()
	src := Abs(t, dir)
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() && (rel == "dist" || rel == ".pogo") {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	module := "github.com/pavelgj/pogo/e2e/" + filepath.Base(src)
	goMod := fmt.Sprintf("module %s\n\ngo 1.27.0\n\nrequire github.com/pavelgj/pogo v0.0.0\n\nreplace github.com/pavelgj/pogo => %s\n", module, RepoRoot)
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

// DevServer is a running `pogo dev`.
type DevServer struct {
	URL  string
	Dir  string // the app dir being served
	proc *process
	logs *syncBuffer
}

// Dev runs `pogo dev` (Go compiler) on an absolute app dir, usually from CopyApp,
// until the test ends.
func Dev(t testing.TB, dir string) *DevServer {
	t.Helper()
	SkipIfShort(t)
	d := &DevServer{Dir: dir, logs: &syncBuffer{}}
	d.proc = startProcess(t, d.logs, func(addr string) *exec.Cmd {
		cmd := exec.Command(pogoBin, "dev", "--dir", dir, "--addr", addr, "--compiler", string(Go))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off")
		return cmd
	})
	d.URL = d.proc.url
	return d
}

// Logs returns pogo dev's output so far.
func (d *DevServer) Logs() string { return d.logs.String() }

// Open loads path in a new page and waits for hydration.
func (d *DevServer) Open(t testing.TB, path string) *Page {
	t.Helper()
	return OpenURL(t, d.URL, path)
}

// WriteFile writes content to a path relative to the app dir.
func (d *DevServer) WriteFile(t testing.TB, rel, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(d.Dir, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// WriteFileAtomic writes via a temp file and rename, the way many tools (Tailwind,
// editors) save, which watchers see as a create rather than a write.
func (d *DevServer) WriteFileAtomic(t testing.TB, rel, content string) {
	t.Helper()
	path := filepath.Join(d.Dir, rel)
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp")
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// ReadFile reads a file relative to the app dir.
func (d *DevServer) ReadFile(t testing.TB, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.Dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ReplaceInFile replaces the single occurrence of old with new in a file.
func (d *DevServer) ReplaceInFile(t testing.TB, rel, old, new string) {
	t.Helper()
	content := d.ReadFile(t, rel)
	if strings.Count(content, old) != 1 {
		t.Fatalf("%s: expected exactly one %q", rel, old)
	}
	d.WriteFile(t, rel, strings.Replace(content, old, new, 1))
}

// WaitLog waits until pogo dev's output contains substr.
func (d *DevServer) WaitLog(t testing.TB, substr string) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(d.Logs(), substr) {
			return
		}
		time.Sleep(pollInterval)
	}
	t.Fatalf("pogo dev output never contained %q:\n%s", substr, d.Logs())
}

// Interrupt sends SIGINT to pogo dev (not its process group, so pogo itself has to
// stop its children) and waits for it to exit.
func (d *DevServer) Interrupt(t testing.TB) {
	t.Helper()
	interruptProcess(d.proc.cmd)
	select {
	case <-d.proc.exited:
	case <-time.After(15 * time.Second):
		t.Fatalf("pogo dev did not exit after SIGINT:\n%s", d.Logs())
	}
}

// ProcessAlive reports whether a process exists, for leak checks.
func ProcessAlive(pid int) bool { return processAlive(pid) }
