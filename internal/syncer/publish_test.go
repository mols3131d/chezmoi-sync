package syncer

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func testRoot(t *testing.T, path string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func checkGuard(t *testing.T, root *os.Root, path string, mode os.FileMode) error {
	t.Helper()
	parent, err := openParent(root, filepath.Dir(path), nil)
	if err != nil {
		return err
	}
	defer parent.Close()
	guard, err := installGuard(parent, path, entry{Type: "file", ContentsSHA256: digest([]byte("before")), Mode: mode}, ".chezmoi-sync-"+rand.Text())
	if guard != nil {
		guard.Close()
	}
	return err
}

func TestPublishPreservesExistingStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	stage := ".chezmoi-sync-" + rand.Text()
	old := filepath.Join(dir, stage, "original")
	put(t, path, "before")
	put(t, old, "retained")
	if err := checkInstallMetadata(testRoot(t, dir), stage, nil); !errors.Is(err, os.ErrExist) && !errors.Is(err, syscall.EISDIR) {
		t.Fatalf("expected stage collision: %v", err)
	}
	expect(t, path, "before")
	expect(t, old, "retained")
}

func TestPublishPreservesChangedMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	path := filepath.Join(t.TempDir(), "file")
	put(t, path, "before")
	err := checkGuard(t, testRoot(t, filepath.Dir(path)), path, 0o644)
	if !errors.Is(err, errChanged) {
		t.Fatalf("permission change missed: %v", err)
	}
	expect(t, path, "before")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("overrode new permissions")
	}
}

func TestPublishAfterParentChange(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "sub")
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	put(t, filepath.Join(outside, "file"), "before")
	if err := os.Rename(dir, filepath.Join(root, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlink permission: %v", err)
		}
		t.Fatal(err)
	}
	seed, err := os.Stat(filepath.Join(outside, "file"))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkGuard(t, testRoot(t, root), path, seed.Mode().Perm()); err == nil {
		t.Error("published through a changed parent")
	}
	expect(t, filepath.Join(outside, "file"), "before")
	expect(t, filepath.Join(root, "moved", "file"), "before")
}

func TestPublishPreservesNewDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, filepath.Join(path, "new"), "user data")
	if err := checkGuard(t, testRoot(t, dir), path, 0o600); err == nil {
		t.Error("expected a conflict with the directory")
	}
	expect(t, filepath.Join(path, "new"), "user data")
}
