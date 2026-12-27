//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestCaptureUmask(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Unix replacement requires Linux read leases")
	}
	bin := buildCLI(t)
	for _, tc := range []struct {
		name     string
		source   string
		process  int
		config   string
		original os.FileMode
	}{
		{"process", "private_example", 0o077, "", 0o644},
		{"configuration", "private_example", 0o022, "umask = 63\n", 0o644},
		{"stricter source", "private_example", 0o022, "", 0o600},
		{"preserve name", "example", 0o022, "umask = 63\n", 0o644},
		{"recovery", "private_example", 0o077, "umask = 63\n", 0o644},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSandbox(t, bin)
			// Subprocesses inherit the mask. Keep these cases sequential.
			previous := syscall.Umask(tc.process)
			defer syscall.Umask(previous)
			if tc.config != "" {
				save(t, s.home, ".config/chezmoi/chezmoi.toml", tc.config)
			}
			s.baseline(t, tc.source)
			source := filepath.Join(s.src, tc.source)
			if err := os.Chmod(source, tc.original); err != nil {
				t.Fatal(err)
			}
			save(t, s.home, "example", "private edit\n")
			s.json(t, "sync", "--dry-run", "example").expect(t, true, "")
			if mode(t, source) != tc.original {
				t.Fatal("preview changed source permissions")
			}
			if tc.name == "recovery" {
				s.probe(t, "fail-state").json(t, "sync", "--apply", "example").expect(t, true, "chezmoi state")
				s.json(t, "recover", "--apply", "example").expect(t, true, "")
			} else {
				s.json(t, "sync", "--apply", "example").expect(t, true, "", "example")
			}
			checkFile(t, s.src, tc.source, "private edit\n")
			if tc.source == "example" {
				// Restoring example alongside private_example would leave
				// two source entries for the same home path.
				wantMissing(t, s.src, "private_example")
			}
			if got := mode(t, source); got != 0o600 {
				t.Fatalf("source mode %o, want 0600", got)
			}
			s.json(t, "status", "example").plan(t)
		})
	}
}

// Kill the isolated process group so a timed-out CLI cannot leave
// chezmoi or Git running while the sandbox is removed.
func cancelTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 5 * time.Second
}
