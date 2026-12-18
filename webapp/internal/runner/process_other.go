//go:build !windows

package runner

import (
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {}

func killTree(pid int) {
	if pid <= 0 {
		return
	}
	// Negative pid targets the whole process group on Unix.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
