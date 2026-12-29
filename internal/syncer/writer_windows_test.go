package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func openTestWriter(t *testing.T, path string) *os.File {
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

func TestPublishRefusesDeleteSharingWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	editor := openTestWriter(t, path)
	info, err := editor.Stat()
	if err != nil {
		t.Fatal(err)
	}
	err = checkGuard(t, testRoot(t, dir), path, info.Mode().Perm())
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("expected sharing violation, got %v", err)
	}
	expect(t, path, "before")
	if _, err := editor.WriteAt([]byte("edited"), 0); err != nil {
		t.Fatal(err)
	}
	expect(t, path, "edited")
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected staging files: %v (%v)", entries, err)
	}
}

func TestWriterGuardDeniesWritesAcrossRename(t *testing.T) {
	dir := t.TempDir()
	root := testRoot(t, dir)
	put(t, filepath.Join(dir, "file"), "before")
	guard, err := openGuardedFile(root, "file")
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	if err := root.Rename("file", "original"); err != nil {
		t.Fatal(err)
	}
	if writer, err := root.OpenFile("original", os.O_WRONLY, 0); err == nil {
		writer.Close()
		t.Fatal("opened displaced original for writing")
	} else if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("expected sharing violation, got %v", err)
	}
	expect(t, filepath.Join(dir, "original"), "before")
}

func TestWriterGuardRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "target"), "before")
	if err := os.Symlink("target", filepath.Join(dir, "file")); err != nil {
		t.Skipf("symlink permission: %v", err)
	}
	if guard, err := openGuardedFile(testRoot(t, dir), "file"); err == nil {
		guard.Close()
		t.Fatal("guard followed symlink")
	}
}

// A successful apply must replace the checked name while the guard stays
// open. Writing in place would also overwrite the unmanaged hard link.
func TestGuardedReplacementPreservesOtherNames(t *testing.T) {
	f := setup(t)
	f.baseline(t, "example")
	target := filepath.Join(f.dest, "example")
	alias := filepath.Join(f.dest, "unmanaged")
	if err := os.Link(target, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	put(t, filepath.Join(f.src, "example"), "replacement\n")
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err != nil {
		t.Fatal(err)
	}
	expect(t, target, "replacement\n")
	expect(t, alias, "original\n")
}
