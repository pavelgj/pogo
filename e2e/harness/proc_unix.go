//go:build unix

package harness

import (
	"os/exec"
	"syscall"
)

// setProcessGroup starts cmd in its own process group, so cleanup also reaches the
// processes it spawns (pogo dev runs the app server and devProcesses as children).
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killProcessGroup(cmd *exec.Cmd) {
	signalGroup(cmd, syscall.SIGKILL)
}

func interruptProcess(cmd *exec.Cmd) {
	// Only the leader: pogo dev must stop its own children, which is what the
	// devProcesses cleanup test checks.
	if cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGINT)
	}
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, sig)
	}
}

// processAlive reports whether pid still exists (signal 0 probes without sending).
func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
