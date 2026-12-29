package syncer

import (
	"os"
	"strings"
	"testing"
)

func TestSnapshotLimit(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	check := func(t *testing.T, want int) {
		t.Helper()
		got, err := readSnapshotLimit(root)
		if got != want || (err != nil) != (want == 0) {
			t.Fatalf("want %d (zero means rejection), got %d, %v", want, got, err)
		}
	}
	check(t, 3)
	for _, tc := range []struct {
		data string
		want int
	}{
		{"1", 1},
		{" 12\r\n", 12},
		{"2147483647", 2147483647},
		{"2147483648", 0},
		{"", 0},
		{"\n", 0},
		{"0", 0},
		{"-1", 0},
		{"+2", 0},
		{"2.5", 0},
		{"3\n4", 0},
		{"0x10", 0},
		{"abc", 0},
		{strings.Repeat(" ", 64) + "1", 0},
	} {
		t.Run(tc.data, func(t *testing.T) {
			if err := root.WriteFile(snapshotLimitFile, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			check(t, tc.want)
		})
	}
	if err := root.Remove(snapshotLimitFile); err != nil {
		t.Fatal(err)
	}
	if err := root.Mkdir(snapshotLimitFile, 0o700); err != nil {
		t.Fatal(err)
	}
	check(t, 0)
}

func TestSnapshotLimitDanglingLink(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Symlink("missing", snapshotLimitFile); err != nil {
		t.Skip(err)
	}
	if _, err := readSnapshotLimit(root); err == nil {
		t.Fatal("dangling link silently reset retention")
	}
}
