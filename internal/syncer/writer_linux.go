package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func checkReplacementOwner(dir *os.Root, next string, original os.FileInfo) error {
	staged, err := dir.Lstat(next)
	if err != nil {
		return err
	}
	if !sameOwner(original, staged) {
		return errors.New("replacement would change file owner or group; review required")
	}
	return nil
}

func sameOwner(a, b os.FileInfo) bool {
	before := a.Sys().(*syscall.Stat_t)
	after := b.Sys().(*syscall.Stat_t)
	return before.Uid == after.Uid && before.Gid == after.Gid
}

// Replacement creates a new inode. Do not discard metadata that chezmoi's
// file mode and content digest cannot represent or safely transfer.
func checkReplacementMetadata(path string) error {
	// The staging directory inherits the parent's default ACL and passes
	// it on to the staged file. chmod alone only changes the ACL mask.
	if _, err := unix.Getxattr(filepath.Dir(path), "system.posix_acl_default", nil); err == nil {
		return errors.New("replacement would inherit a default POSIX ACL")
	} else if !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.ENOTSUP) {
		return fmt.Errorf("check default POSIX ACL: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return errors.New("cannot check file metadata before replacement")
	}
	defer f.Close()
	return checkFileMetadata(f)
}

func checkFileMetadata(f *os.File) error {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("cannot confirm regular file metadata")
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("replacement would discard special permission bits")
	}
	defer runtime.KeepAlive(f)
	fd := int(f.Fd())
	size, err := unix.Flistxattr(fd, nil)
	if errors.Is(err, unix.ENOTSUP) || (err == nil && size == 0) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check extended attributes: %w", err)
	}
	names := make([]byte, size)
	n, err := unix.Flistxattr(fd, names)
	if err != nil {
		return fmt.Errorf("list extended attributes: %w", err)
	}
	for name := range strings.SplitSeq(string(names[:n]), "\x00") {
		if name == "system.posix_acl_access" {
			return errors.New("file has a POSIX access ACL; review required")
		}
		if strings.HasPrefix(name, "user.") || name == "security.capability" {
			return errors.New("file has extended attributes or capabilities; review required")
		}
	}
	return nil
}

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
	if err := checkFileMetadata(f); err != nil {
		return errors.Join(errChanged, err)
	}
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
