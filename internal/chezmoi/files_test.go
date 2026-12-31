package chezmoi

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/testenv"
)

func TestReadFileDistinguishesAbsentEmptyAndDirectory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	if file, err := ReadFile(path); err != nil || file.Digest != "" {
		t.Fatalf("missing file: %q %v", file.Digest, err)
	}
	testenv.Put(t, path, "")
	if file, err := ReadFile(path); err != nil || len(file.Contents) != 0 || file.Digest == "" {
		t.Fatalf("empty file: %q %v", file.Digest, err)
	}
	if _, err := ReadFile(root); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("directory read: %v", err)
	}
}

func TestSymlinkBoundaries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "file")
	testenv.Put(t, target, "untouched")
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create directory symlink: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := missingParents(root, filepath.Join("link", "file")); err == nil {
		t.Fatal("accepted a symlink parent")
	}
	leaf := filepath.Join(root, "leaf")
	if err := os.Symlink(target, leaf); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(leaf); err == nil {
		t.Fatal("followed a symlink leaf")
	}
	testenv.Expect(t, target, "untouched")
}
