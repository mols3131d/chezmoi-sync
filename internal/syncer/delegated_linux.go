package syncer

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Keep opportunistic protection on filesystems with read leases. EAGAIN
// is an open writer, not a reason to try again without protection.
func leaseUnavailable(dir *os.Root, err error) bool {
	if errors.Is(err, unix.EAGAIN) {
		return false
	}
	if errors.Is(err, unix.EOPNOTSUPP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EPERM) {
		return true
	}
	var fs unix.Statfs_t
	return unix.Statfs(dir.Name(), &fs) == nil && fs.Type == unix.V9FS_MAGIC
}
