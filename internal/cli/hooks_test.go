package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRunBeforeBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh syntax")
	}
	dir := t.TempDir()
	err := runBeforeBuild(dir, []string{"echo one > a.txt", "cat a.txt > b.txt && echo two >> b.txt"})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "b.txt"))
	if string(got) != "one\ntwo\n" {
		t.Fatalf("commands should run in order in the project dir, got %q", got)
	}

	err = runBeforeBuild(dir, []string{"exit 3", "touch never.txt"})
	if err == nil || !strings.Contains(err.Error(), "exit 3") {
		t.Fatalf("expected failure naming the command, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "never.txt")); err == nil {
		t.Fatal("commands after a failure must not run")
	}
}

func TestDevProcessesStopKillsChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are POSIX-only")
	}
	dir := t.TempDir()
	// `&& true` keeps sh alive as the parent of sleep, so this checks that the whole
	// group is signalled rather than just the wrapper.
	procs := startDevProcesses(dir, []string{"echo $$ > pid.txt; sleep 30 && true"})
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "pid.txt")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("dev process did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}

	start := time.Now()
	procs.stop()
	if d := time.Since(start); d > 1500*time.Millisecond {
		t.Fatalf("stop should interrupt promptly, took %s", d)
	}
	out, _ := shellCommand(dir, "pgrep -g "+pgid(t, dir)+" || true").Output()
	if len(bytes.TrimSpace(out)) > 0 {
		t.Fatalf("process group still running after stop: %s", out)
	}
}

func pgid(t *testing.T, dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "pid.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// The shell is the group leader (Setpgid), so its pid is the group id.
	return strings.TrimSpace(string(raw))
}

func TestPrefixWriter(t *testing.T) {
	var out bytes.Buffer
	w := newPrefixWriter(&out, "[tw] ")
	_, _ = w.Write([]byte("Rebuilding...\nDone in 4"))
	_, _ = w.Write([]byte("2ms\n"))
	if got, want := out.String(), "[tw] Rebuilding...\n[tw] Done in 42ms\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
