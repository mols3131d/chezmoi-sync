//go:build unix

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// Kill the isolated process group so a timed-out CLI cannot leave
// chezmoi or Git running while the sandbox is removed.
func cancelTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
}
