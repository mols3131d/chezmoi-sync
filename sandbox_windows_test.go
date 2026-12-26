package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// /T includes child processes such as chezmoi and Git. Bound cleanup as
// well as the command, and let os/exec kill the process if taskkill fails.
func cancelTree(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		kill := filepath.Join(os.Getenv("SystemRoot"), "System32", "taskkill.exe")
		return exec.CommandContext(ctx, kill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
	cmd.WaitDelay = 5 * time.Second
}
