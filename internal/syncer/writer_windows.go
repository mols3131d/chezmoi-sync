package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Denying write sharing rejects existing writers as well as new ones.
// Delete sharing lets us rename the guarded file.
func openGuardedFile(dir *os.Root, name string) (*os.File, error) {
	f, err := openRelative(dir, name, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err == windows.ERROR_SHARING_VIOLATION {
		return nil, fmt.Errorf("file open for writing or in use, close it and retry: %w", err)
	}
	return f, err
}

// Open a single component relative to the checked parent without following links.
func openRelative(dir *os.Root, name string, share uint32) (*os.File, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		return nil, os.ErrInvalid
	}
	parent, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	component, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(parent.Fd()),
		ObjectName:    component,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var h windows.Handle
	err = windows.NtCreateFile(&h, windows.FILE_GENERIC_READ, &attrs, &windows.IO_STATUS_BLOCK{}, nil, 0,
		share, windows.FILE_OPEN,
		windows.FILE_NON_DIRECTORY_FILE|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err == windows.STATUS_SHARING_VIOLATION {
		return nil, windows.ERROR_SHARING_VIOLATION
	}
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

// The share mode remains in force until the handle closes.
func checkWriterGuard(*os.File) error { return nil }
