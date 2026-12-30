package testenv

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func OpenWriter(t *testing.T, path string) *os.File {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	// This writer permits a rename and would keep writing to the displaced file.
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	editor := os.NewFile(uintptr(h), path)
	t.Cleanup(func() { editor.Close() })
	return editor
}
