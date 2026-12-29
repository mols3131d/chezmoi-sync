package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func snapshotIDs(t *testing.T, s sandbox) []string {
	t.Helper()
	dirs, err := os.ReadDir(filepath.Join(s.home, ".chezmoi-sync", "snapshots"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range dirs {
		out = append(out, d.Name())
	}
	return out
}

func TestSnapshotInventory(t *testing.T) {
	bin := buildCLI(t)
	s := newSandbox(t, bin)
	s.baseline(t, "exact_cfg/b")
	save(t, s.src, "exact_cfg/b", "conflicting source\n")
	save(t, s.home, "cfg/b", "conflicting home\n")
	save(t, s.home, "cfg/local", "unmanaged\n")
	save(t, s.src, "a", "new\n")
	save(t, s.src, "create_once", "first\n")
	save(t, s.src, "encrypted_secret", "invalid ciphertext\x00")
	save(t, s.home, "secret", "plaintext\n")
	save(t, s.src, "modify_text", "#!/bin/sh\ntouch \"$HOME/executed\"\nexit 1\n")
	save(t, s.src, "template.tmpl", `{{ fail "template evaluated" }}`)
	save(t, s.src, "symlink_link", "target\n")
	if runtime.GOOS != "windows" {
		if err := os.Symlink("unmanaged-target", filepath.Join(s.home, "link")); err != nil {
			t.Fatal(err)
		}
	}
	save(t, s.src, "external_cache/file", "external source\n")
	save(t, s.home, "cache/file", "external home\n")
	save(t, s.src, ".chezmoiexternal.toml", `["remote"]
type="file"
url="https://example.invalid/file"
["repo"]
type="git-repo"
url="https://example.invalid/repo"
`)
	save(t, s.home, "remote", "preserve\n")
	save(t, s.home, "repo/file", "preserve\n")

	s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	wantMissing(t, s.home, "executed")
	checkFile(t, s.home, "remote", "preserve\n")
	checkFile(t, s.home, "repo/file", "preserve\n")
	checkFile(t, s.home, "cache/file", "external home\n")
	checkFile(t, s.home, "cfg/local", "unmanaged\n")
	ids := snapshotIDs(t, s)
	if len(ids) != 1 {
		t.Fatalf("unexpected snapshot list %v", ids)
	}
	dir := filepath.Join(s.home, ".chezmoi-sync", "snapshots", ids[0])
	type side struct{ Kind, SHA256 string }
	var m struct {
		Status  string
		Paths   []string
		Entries map[string]struct {
			Home, Source side
			PostHome     side `json:"post_home"`
			PostSource   side `json:"post_source"`
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Status != "complete" || !slices.Equal(m.Paths, []string{"a"}) || len(m.Entries) != 7 {
		t.Fatalf("unexpected snapshot contents: status=%s paths=%v entries=%d", m.Status, m.Paths, len(m.Entries))
	}
	want := map[string]string{
		"a": "a", "cfg/b": "exact_cfg/b", "once": "create_once", "secret": "encrypted_secret",
		"text": "modify_text", "template": "template.tmpl", "link": "symlink_link",
	}
	for path, source := range want {
		e := m.Entries[path]
		data, err := os.ReadFile(filepath.Join(s.src, source))
		if err != nil {
			t.Fatal(err)
		}
		if e.Source.Kind != "file" || e.Source.SHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) || e.PostSource != e.Source {
			t.Errorf("invalid raw source for %s", path)
		}
		checkFile(t, filepath.Join(dir, "blobs"), e.Source.SHA256, string(data))
		if path != "a" && e.Home != e.PostHome {
			t.Errorf("changed unselected %q", path)
		}
	}
	if a := m.Entries["a"]; a.Home.Kind != "absent" || a.PostHome != a.Source {
		t.Fatal("missing before and after states for a")
	}
	checkFile(t, filepath.Join(dir, "blobs"), m.Entries["cfg/b"].Home.SHA256, "conflicting home\n")
	checkFile(t, filepath.Join(dir, "blobs"), m.Entries["secret"].Home.SHA256, "plaintext\n")
	if runtime.GOOS != "windows" {
		if m.Entries["link"].Home.Kind != "symlink" {
			t.Fatal("missing home link")
		}
		checkFile(t, filepath.Join(dir, "blobs"), m.Entries["link"].Home.SHA256, "unmanaged-target")
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.Mode().Perm()&0o077 != 0 {
				t.Errorf("non-private snapshot entry: %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestSnapshotRetention(t *testing.T) {
	requireReplacement(t)
	s := newSandbox(t, buildCLI(t))
	for i := 1; i <= 3; i++ {
		save(t, s.src, "a", fmt.Sprintf("value %d\n", i))
		s.json(t, "sync", "--apply").expect(t, true, "", "a")
	}
	previous := snapshotIDs(t, s)
	if len(previous) != 3 {
		t.Fatalf("expected three completed snapshots, got %v", previous)
	}
	s.json(t, "sync", "--apply").expect(t, false, "")
	save(t, s.src, "a", "last\n")
	s.json(t, "sync", "--dry-run").expect(t, true, "")
	s.json(t, "status").plan(t, "apply a")

	// Even though a is present and selected, an unreadable create_ target
	// truncates the full inventory needed for the recovery copy.
	save(t, s.src, "create_z", "once\n")
	if err := os.Mkdir(filepath.Join(s.home, "z"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.json(t, "sync", "--apply", "a").expect(t, false, "incomplete managed")
	checkFile(t, s.home, "a", "value 3\n")
	if got := snapshotIDs(t, s); !slices.Equal(got, previous) {
		t.Fatalf("lost existing snapshots: %v", got)
	}

	if err := os.Remove(filepath.Join(s.src, "create_z")); err != nil {
		t.Fatal(err)
	}
	save(t, s.src, "z", "ordinary\n")
	s.json(t, "sync", "--apply", "a").expect(t, false, "unsupported destination entry")
	checkFile(t, s.home, "a", "value 3\n")
	if got := snapshotIDs(t, s); !slices.Equal(got, previous) {
		t.Fatalf("failed capture changed snapshots: %v", got)
	}
	if err := os.Remove(filepath.Join(s.src, "z")); err != nil {
		t.Fatal(err)
	}
	s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	ids := snapshotIDs(t, s)
	if len(ids) != 3 || !slices.Equal(ids[:2], previous[1:]) || slices.Contains(previous, ids[2]) {
		t.Fatalf("expected fourth snapshot to replace oldest, had %v got %v", previous, ids)
	}

	var result struct {
		Snapshots []struct {
			Index int
			ID    string
		}
	}
	if err := json.Unmarshal([]byte(s.tool(t, s.bin, "status", "--json")), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Snapshots) != 3 {
		t.Fatal("missing retained snapshots in status")
	}
	for i, snap := range result.Snapshots {
		if snap.Index != i+1 || snap.ID != ids[2-i] {
			t.Errorf("unexpected snapshot order: %v", result.Snapshots)
		}
	}

	// Slot 3 now represents the instant before the second write.
	id := s.previewRestore(t, "3", restoreAction{Path: "a", Home: "replace", Source: "replace", Baseline: "set", LaterEdit: true})
	if id != previous[1] {
		t.Fatalf("slot 3 selected %q, want %q", id, previous[1])
	}
	s.json(t, "restore", "--apply", "--force", "3").expect(t, true, "")
	checkFile(t, s.home, "a", "value 1\n")
	checkFile(t, s.src, "a", "value 2\n")
	s.json(t, "status").plan(t, "apply a")
}

// A home path inside the checkout would let restoring an unselected entry
// overwrite an unrelated source. A sibling with a common prefix is safe.
func TestSnapshotCheckoutOverlap(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	rel, err := filepath.Rel(s.home, s.src)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatal("expected sandbox source below home")
	}
	// Encode the source directory's actual home path (also on Windows).
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			parts[i] = "dot_" + part[1:]
		}
	}
	name := strings.Join(parts, "/")
	save(t, s.src, "a", "selected\n")
	save(t, s.src, name+"/b", "unsafe\n")
	s.json(t, "sync", "--apply", "a").expect(t, false, "overlaps")
	wantMissing(t, s.home, "a")
	wantMissing(t, s.src, "b")
	if got := snapshotIDs(t, s); len(got) != 0 {
		t.Fatalf("created snapshot for an unsafe inventory: %v", got)
	}
	if err := os.Rename(filepath.Join(s.src, name), filepath.Join(s.src, name+"-other")); err != nil {
		t.Fatal(err)
	}
	s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	checkFile(t, s.home, "a", "selected\n")
}
