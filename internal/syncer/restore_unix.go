//go:build unix

package syncer

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func restoreParentID(info os.FileInfo) string {
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d:%d:%d:%o", st.Dev, st.Ino, st.Uid, st.Gid, info.Mode())
}

func checkRestoreAccess(dir, _ string) error {
	return unix.Access(dir, unix.R_OK|unix.W_OK|unix.X_OK)
}
