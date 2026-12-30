package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/testenv"

	"golang.org/x/sys/windows"
)

func TestPublishRefusesDeleteSharingWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	editor := testenv.OpenWriter(t, path)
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
