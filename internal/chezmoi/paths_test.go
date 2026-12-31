package chezmoi

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSelection(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for _, path := range []string{"dir/file", "~/dir/file", filepath.Join(home, "dir", "file")} {
		got, err := SelectPaths(home, []string{path})
		if err != nil || len(got) != 1 || !got["dir/file"] {
			t.Errorf("selection(%q) = %v, %v; want only dir/file", path, got, err)
		}
	}

	for _, tc := range []struct{ path, rejected string }{
		{"../outside", "../outside"},
		{".", "."},
		{"", ""},
		{filepath.Join(root, "outside"), filepath.Join("..", "outside")},
	} {
		for _, paths := range [][]string{{tc.path}, {"pending", tc.path}, {tc.path, "pending"}} {
			got, err := SelectPaths(home, paths)
			if len(got) != 0 || err == nil || !strings.Contains(err.Error(), strconv.Quote(tc.rejected)) {
				t.Errorf("selection(%q) = %v, %v; want rejection of %q and no selected files", paths, got, err, tc.rejected)
			}
		}
	}
}

func TestMissingParents(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "existing")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(dir, "a"), filepath.Join(dir, "a", "b")}
	got, err := missingParents(root, filepath.Join("existing", "a", "b", "file"))
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("expected creation order %v, got %v, %v", want, got, err)
	}
	if _, err := os.Stat(want[0]); !os.IsNotExist(err) {
		t.Fatal("inspection created a parent")
	}
}
