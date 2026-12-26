//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package syncer

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

func lockJournal(dir *os.Root) (*os.File, error) {
	f, err := dir.OpenFile("lock", os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	// Closing the last inherited descriptor releases the lock. Explicit
	// LOCK_UN would also release it on behalf of a still-running child.
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func inheritLock(cmd *exec.Cmd, f *os.File) {
	cmd.ExtraFiles = []*os.File{f}
}

func syncDir(dir *os.Root) error {
	d, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
