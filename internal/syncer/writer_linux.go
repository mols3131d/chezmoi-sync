package syncer

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

func openGuardedFile(dir *os.Root, name string) (*os.File, error) {
	// Avoid blocking on another lease or a FIFO substituted after Lstat.
	f, err := dir.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	if err := acquireReadLease(f.Fd()); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func acquireReadLease(fd uintptr) error {
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(fd), &fs); err != nil {
		return err
	}
	// A Linux lease on a WSL 9p mount cannot exclude Windows writers.
	if fs.Type == unix.V9FS_MAGIC {
		return errors.New("replacement unsupported on 9p mounts such as WSL Windows drives")
	}
	if _, err := unix.FcntlInt(fd, unix.F_SETLEASE, unix.F_RDLCK); err != nil {
		if errors.Is(err, unix.EAGAIN) {
			return fmt.Errorf("file open for writing or in use, close it and retry: %w", err)
		}
		return fmt.Errorf("replacement requires a Linux read lease: %w", err)
	}
	// Query the lease on this descriptor. Suppress its SIGIO notifications
	// without changing signal handling for the rest of the process.
	if _, err := unix.FcntlInt(fd, unix.F_SETOWN, 0); err != nil {
		return fmt.Errorf("disable read lease notifications: %w", err)
	}
	return nil
}

func checkWriterGuard(f *os.File) error {
	// F_GETLEASE reports F_UNLCK even when a writer is still waiting for
	// the lease to break. Closing the file will let that writer proceed.
	lease, err := unix.FcntlInt(f.Fd(), unix.F_GETLEASE, 0)
	runtime.KeepAlive(f)
	if err != nil {
		return fmt.Errorf("check read lease: %w", err)
	}
	if lease != unix.F_RDLCK {
		return fmt.Errorf("read lease interrupted by a concurrent writer: %w", errChanged)
	}
	return nil
}
