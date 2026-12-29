package syncer

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func restoreParentID(info os.FileInfo) string {
	st := info.Sys().(*syscall.Win32FileAttributeData)
	return fmt.Sprintf("%d:%o", st.CreationTime.Nanoseconds(), info.Mode())
}

func checkRestoreAccess(dir, action string) error {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	access := uint32(windows.FILE_WRITE_DATA) // FILE_ADD_FILE for directories
	switch action {
	case "mkdir":
		access = windows.FILE_APPEND_DATA // FILE_ADD_SUBDIRECTORY
	case "remove", "rmdir-if-empty":
		access = 0x40 // FILE_DELETE_CHILD
	}
	h, err := windows.CreateFile(path, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}
