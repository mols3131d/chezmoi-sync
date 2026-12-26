package syncer

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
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

func publish(base *os.Root, path string, data []byte, mode os.FileMode, previous string, previousMode os.FileMode) (bool, error) {
	return publishStaged(base, path, data, mode, previous, previousMode, ".chezmoi-sync-"+rand.Text())
}

func TestPublish(t *testing.T) {
	before := digest([]byte("before"))
	for _, tc := range []struct {
		name, existing, previous, want string
		success                        bool
	}{
		{"create", "", "", "checked", true},
		{"replace", "before", before, "checked", true},
		{"late edit", "new edit", before, "new edit", false},
		{"late creation", "created", "", "created", false},
		{"late deletion", "", before, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "file")
			var mode os.FileMode
			if tc.existing != "" {
				put(t, path, tc.existing)
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				mode = info.Mode().Perm()
			}
			written, err := publish(testRoot(t, dir), path, []byte("checked"), 0o600, tc.previous, mode)
			if tc.name == "replace" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
				if written || !errors.Is(err, errors.ErrUnsupported) {
					t.Fatalf("expected unsupported replacement, got written=%t, err=%v", written, err)
				}
				expect(t, path, "before")
				return
			}
			if written != tc.success || (err == nil) != tc.success {
				t.Fatalf("written=%t, expected success=%t: %v", written, tc.success, err)
			}
			if tc.want == "" {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("deleted file recreated: %v", err)
				}
			} else {
				expect(t, path, tc.want)
			}
			if leftovers, err := filepath.Glob(filepath.Join(dir, ".chezmoi-sync-*")); err != nil || len(leftovers) > 0 {
				t.Fatalf("unexpected staging files: %v (%v)", leftovers, err)
			}
		})
	}
}

func TestPublishPreservesExistingStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	stage := ".chezmoi-sync-" + rand.Text()
	old := filepath.Join(dir, stage, "original")
	put(t, path, "before")
	put(t, old, "retained")
	written, err := publishStaged(testRoot(t, dir), path, []byte("synced"), 0o600,
		digest([]byte("before")), 0o600, stage)
	if written || !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected stage collision, got written=%t, err=%v", written, err)
	}
	expect(t, path, "before")
	expect(t, old, "retained")
}

func TestPublishPreservesCompetingSaveOnRollback(t *testing.T) {
	dir := t.TempDir()
	root := testRoot(t, dir)
	old := filepath.Join(".chezmoi-sync-"+rand.Text(), "original")
	put(t, filepath.Join(dir, old), "before")
	put(t, filepath.Join(dir, "file"), "edited")
	moved := displacedFile{dir: root, name: "file", original: old}
	if err := moved.finish(false); err == nil {
		t.Fatal("rollback did not report a competing save")
	}
	expect(t, filepath.Join(dir, "file"), "edited")
	expect(t, filepath.Join(dir, old), "before")
}

func TestPublishPreservesChangedMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions")
	}
	path := filepath.Join(t.TempDir(), "file")
	put(t, path, "before")
	written, err := publish(testRoot(t, filepath.Dir(path)), path, []byte("checked"), 0o644, digest([]byte("before")), 0o644)
	if written || !errors.Is(err, errChanged) {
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
	if written, err := publish(testRoot(t, root), path, []byte("checked"), 0o600, digest([]byte("before")), seed.Mode().Perm()); written || err == nil {
		t.Error("published through a changed parent")
	}
	expect(t, filepath.Join(outside, "file"), "before")
	expect(t, filepath.Join(root, "moved", "file"), "before")
}

func TestPublishPreservesNewDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, filepath.Join(path, "new"), "user data")
	if written, err := publish(testRoot(t, dir), path, []byte("checked"), 0o600, digest([]byte("before")), 0o600); written || err == nil {
		t.Error("expected a conflict with the directory")
	}
	expect(t, filepath.Join(path, "new"), "user data")
}
