//go:build windows

package cli

import "os/exec"

// Windows has no POSIX process groups. Kill only terminates the cmd.exe wrapper,
// so a tool it spawned may outlive `pogo dev` (best effort).
func setProcessGroup(cmd *exec.Cmd) {}

func interruptGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
