package syncer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestPlanInvalidated(t *testing.T) {
	env := setup(t)
	env.baseline(t, "example")
	put(t, filepath.Join(env.dest, "example"), "home edit")
	cfg, err := env.config()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.openRoots(); err != nil {
		t.Fatal(err)
	}
	defer cfg.closeRoots()
	plan, err := env.plan(cfg, nil, true)
	if err != nil || len(plan) != 1 || plan[0].Action != capture {
		t.Fatalf("unexpected plan: %v %v", plan, err)
	}
	for _, side := range []string{"source", "home"} {
		t.Run(side, func(t *testing.T) {
			src, home := "original\n", "home edit"
			if side == "source" {
				src = "later source edit"
			} else {
				home = "later home edit"
			}
			put(t, filepath.Join(env.src, "example"), src)
			put(t, filepath.Join(env.dest, "example"), home)
			if err := env.writeFile(cfg, plan[0], &Report{}); err == nil || !strings.Contains(err.Error(), "changed since planning") {
				t.Fatalf("expected stale plan rejection, got %v", err)
			}
			expect(t, filepath.Join(env.src, "example"), src)
			expect(t, filepath.Join(env.dest, "example"), home)
		})
	}
}

func TestRequestValidation(t *testing.T) {
	path := []string{"example"}
	for _, tc := range []struct {
		request Request
		want    bool
	}{
		{Request{Command: "status", Paths: path}, true},
		{Request{Command: "status", Apply: true}, false},
		{Request{Command: "status", DryRun: true}, false},
		{Request{Command: "update"}, true},
		{Request{Command: "update", Paths: path}, false},
		{Request{Command: "update", Apply: true}, false},
		{Request{Command: "update", DryRun: true}, false},
		{Request{Command: "sync"}, true},
		{Request{Command: "sync", Apply: true, Paths: path}, true},
		{Request{Command: "sync", DryRun: true, Paths: path}, true},
		{Request{Command: "sync", Apply: true, DryRun: true}, false},
		{Request{Command: "unknown"}, false},
	} {
		if tc.request.valid() != tc.want {
			t.Errorf("valid(%+v) should be %t", tc.request, tc.want)
		}
	}
}

func TestReportHidesInternalState(t *testing.T) {
	change := Change{
		Path: "example", Action: capture, Status: "MM", Reason: "home changed",
		file: managedFile{Absolute: "private-home", SourceAbsolute: "private-source"},
		home: "private-local-digest", target: "private-target-digest",
	}
	data, err := json.Marshal(Report{Changes: []Change{change}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("private-")) || !bytes.Contains(data, []byte("example")) {
		t.Fatal("report must expose the relative path and keep diagnostic data private")
	}
}

// The filesystem is real. These entries must be rejected before rendering.
func TestInspectUnsafeEntries(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "blocker"), "parent is a file")
	for _, tc := range []struct {
		path, status, source, reason string
	}{
		{"directory", " M", "directory", "not a regular file"},
		{"blocker/child", " A", "child", "parent directory"},
		{"removed", " D", "removed", "removal"},
		{"missing", "DA", "missing", "deleted at home"},
		{"special", " M", "modify_special", "special source"},
		{"created", " A", "create_created", "special source"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			item := Change{
				Path: tc.path, Status: tc.status, Action: review,
				file: managedFile{Absolute: filepath.Join(root, tc.path), SourceAbsolute: tc.source},
			}
			err := (Client{}).inspect(config{DestDir: root}, &item, entry{}, false)
			if err != nil || item.Action != review || !strings.Contains(item.Reason, tc.reason) {
				t.Fatalf("expected review for %q, got %s (%s), %v", tc.reason, item.Action, item.Reason, err)
			}
		})
	}
	item := Change{Path: "expected", Status: " A", file: managedFile{Absolute: filepath.Join(root, "other")}}
	if err := (Client{}).inspect(config{DestDir: root}, &item, entry{}, false); err == nil || !strings.Contains(err.Error(), "inconsistent") {
		t.Fatalf("inconsistent destination accepted or wrong error: %v", err)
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

func TestReadFileDistinguishesAbsentEmptyAndDirectory(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	if _, hash, err := readFile(path); err != nil || hash != "" {
		t.Fatalf("missing file: %q %v", hash, err)
	}
	put(t, path, "")
	if data, hash, err := readFile(path); err != nil || len(data) != 0 || hash == "" {
		t.Fatalf("empty file: %q %v", hash, err)
	}
	if _, _, err := readFile(root); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("directory read: %v", err)
	}
}

func TestSymlinkBoundaries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "file")
	put(t, target, "untouched")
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
	if _, _, err := readFile(leaf); err == nil {
		t.Fatal("followed a symlink leaf")
	}
	expect(t, target, "untouched")
}
