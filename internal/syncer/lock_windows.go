package syncer

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Windows byte-range locks are per process. A handle opened without sharing
// keeps the exclusion in effect until its last inherited copy is closed.
func lockJournal(dir *os.Root) (*os.File, error) {
	f, err := dir.OpenFile("lock", os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return nil, err
	}
	before, statErr := f.Stat()
	if err := f.Close(); err != nil {
		return nil, err
	}
	if statErr != nil {
		return nil, statErr
	}
	lock, err := openRelative(dir, "lock", 0)
	if err != nil {
		return nil, err
	}
	after, err := lock.Stat()
	if err != nil || !os.SameFile(before, after) {
		lock.Close()
		return nil, os.ErrInvalid
	}
	if err := windows.SetHandleInformation(windows.Handle(lock.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func inheritLock(cmd *exec.Cmd, f *os.File) {
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(f.Fd())}}
}

// The record itself is flushed before rename. Windows does not provide
// portable directory fsync semantics.
func syncDir(*os.Root) error { return nil }
