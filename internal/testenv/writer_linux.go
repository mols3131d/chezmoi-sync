package testenv

import (
	"errors"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

// Probe the idle file before opening a competing writer. Checking the
// result of installGuard itself would let a missing lease pass unnoticed.
func SupportsReadLease(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &fs); err != nil {
		t.Fatal(err)
	}
	if fs.Type == unix.V9FS_MAGIC {
		return false // A guest lease cannot exclude host writers on WSL.
	}
	_, err = unix.FcntlInt(f.Fd(), unix.F_SETLEASE, unix.F_RDLCK)
	switch err {
	case nil:
		return true
	case unix.EOPNOTSUPP, unix.EINVAL, unix.ENOSYS, unix.EPERM:
		return false
	default:
		t.Fatalf("probe read lease on idle file: %v", err)
		return false
	}
}

func OpenWriter(t *testing.T, path string) *os.File {
	t.Helper()
	if !SupportsReadLease(t, path) {
		t.Skip("writer exclusion requires a Linux read lease")
	}
	editor, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { editor.Close() })
	return editor
}

func SetAttr(t *testing.T, path string) {
	t.Helper()
	err := unix.Setxattr(path, "user.test", []byte("note"), 0)
	if errors.Is(err, unix.ENOTSUP) {
		t.Skip("filesystem does not support user attributes")
	}
	if err != nil {
		t.Fatal(err)
	}
}
