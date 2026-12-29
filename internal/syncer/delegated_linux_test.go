package syncer

import (
	"fmt"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLeaseUnavailable(t *testing.T) {
	dir := testRoot(t, t.TempDir())
	for _, code := range []unix.Errno{unix.EOPNOTSUPP, unix.EINVAL, unix.ENOSYS, unix.EPERM} {
		if !leaseUnavailable(dir, fmt.Errorf("lease: %w", code)) {
			t.Errorf("refused unsupported lease %v", code)
		}
	}
	if leaseUnavailable(dir, fmt.Errorf("writer: %w", unix.EAGAIN)) {
		t.Error("ignored a conflicting writer")
	}
}
