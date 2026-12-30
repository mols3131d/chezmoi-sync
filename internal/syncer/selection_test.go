package syncer

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSelection(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for _, path := range []string{"dir/file", "~/dir/file", filepath.Join(home, "dir", "file")} {
		got, err := selection(home, []string{path})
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
			got, err := selection(home, paths)
			if len(got) != 0 || err == nil || !strings.Contains(err.Error(), strconv.Quote(tc.rejected)) {
				t.Errorf("selection(%q) = %v, %v; want rejection of %q and no selected files", paths, got, err, tc.rejected)
			}
		}
	}
}
