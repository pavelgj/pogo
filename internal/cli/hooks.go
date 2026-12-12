package cli

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hooks are plain shell command strings (sh -c / cmd /C) so pipes, env vars and
// `&&` work as users expect from package.json-style scripts.
func shellCommand(dir, command string) *exec.Cmd {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir = dir
	return cmd
}

// runBeforeBuild runs pogo.json "beforeBuild" commands in order, stopping at the first failure.
func runBeforeBuild(dir string, commands []string) error {
	for _, c := range commands {
		fmt.Printf("beforeBuild: %s\n", c)
		cmd := shellCommand(dir, c)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("beforeBuild %q: %w", c, err)
		}
	}
	return nil
}

// devProcs are the long-running pogo.json "devProcesses" (e.g. `tailwindcss --watch`).
// They live as long as `pogo dev`; one exiting is logged but does not stop the dev server.
type devProcs struct {
	mu       sync.Mutex
	procs    []*exec.Cmd
	done     []chan struct{}
	stopping atomic.Bool
}

func startDevProcesses(dir string, commands []string) *devProcs {
	d := &devProcs{}
	for _, c := range commands {
		cmd := shellCommand(dir, c)
		// Line-prefixed output keeps interleaved logs readable.
		prefix := "[" + procLabel(c) + "] "
		cmd.Stdout = newPrefixWriter(os.Stdout, prefix)
		cmd.Stderr = newPrefixWriter(os.Stderr, prefix)
		setProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			log.Printf("devProcesses: failed to start %q: %v", c, err)
			continue
		}
		log.Printf("devProcesses: started %q (pid %d)", c, cmd.Process.Pid)
		done := make(chan struct{})
		go func() {
			err := cmd.Wait()
			close(done)
			if err != nil && !d.stopping.Load() {
				log.Printf("devProcesses: %q exited: %v", c, err)
			}
		}()
		d.mu.Lock()
		d.procs = append(d.procs, cmd)
		d.done = append(d.done, done)
		d.mu.Unlock()
	}
	return d
}

// stop interrupts every process group (so `sh -c` children die too), then kills
// whatever is still running after a grace period.
func (d *devProcs) stop() {
	d.stopping.Store(true)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, cmd := range d.procs {
		interruptGroup(cmd)
	}
	deadline := time.After(2 * time.Second)
	for i, done := range d.done {
		select {
		case <-done:
		case <-deadline:
			killGroup(d.procs[i])
			<-done
		}
	}
	d.procs, d.done = nil, nil
}

// procLabel is the first word of the command, e.g. "tailwindcss".
func procLabel(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "proc"
	}
	return fields[0]
}

type prefixWriter struct {
	mu     sync.Mutex
	w      io.Writer
	prefix string
	buf    bytes.Buffer
}

func newPrefixWriter(w io.Writer, prefix string) *prefixWriter {
	return &prefixWriter{w: w, prefix: prefix}
}

// Write emits complete lines only; a trailing partial line waits for its newline.
func (p *prefixWriter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buf.Write(b)
	for {
		line, err := p.buf.ReadBytes('\n')
		if err != nil {
			// Put back the incomplete line.
			rest := append([]byte(nil), line...)
			p.buf.Reset()
			p.buf.Write(rest)
			return len(b), nil
		}
		if _, err := io.WriteString(p.w, p.prefix+string(line)); err != nil {
			return len(b), err
		}
	}
}
