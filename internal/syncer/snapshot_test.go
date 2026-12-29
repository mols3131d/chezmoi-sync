package syncer

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A manifest authorizes writes only to its own recorded local files and
// parent directories. Refuse corrupt metadata before looking up file bytes.
func TestSnapshotManifestValidation(t *testing.T) {
	root := t.TempDir()
	file := fileSnap{Kind: "file", Mode: 0o600, SHA256: digest([]byte("ordinary"))}
	source := file
	source.RelPath = "cfg/file"
	e := snapshotEntry{Path: "cfg/file", Home: file, Source: source, PostHome: file, PostSource: source}
	m := snapshotManifest{
		Version: snapshotVersion, Status: snapStatusInProgress, HomeRoot: root, Checkout: root,
		ID: "snap-000001-test", Seq: 1, Entries: map[string]snapshotEntry{e.Path: e}, Dirs: map[string]dirSnap{"cfg": {Present: true}},
	}
	if err := m.validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{".", "../outside", "cfg/../other", ".git/config", ".chezmoi-sync/lock"} {
		bad := e
		bad.Source.RelPath = invalid
		bad.PostSource = bad.Source
		m.Entries[e.Path] = bad
		if err := m.validate(); err == nil {
			t.Errorf("accepted invalid source %q", invalid)
		}
	}
	m.Entries[e.Path] = e
	m.Dirs["other"] = dirSnap{Created: true}
	if err := m.validate(); err == nil {
		t.Error("accepted unrelated parent removal")
	}
	delete(m.Dirs, "other")
	delete(m.Dirs, "cfg")
	if err := m.validate(); err == nil {
		t.Error("accepted incomplete directory inventory")
	}
}

func TestSnapshotBlobValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blobs")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte("raw source")
	hash := digest(data)
	if err := writeBlob(dir, hash, data); err != nil {
		t.Fatal(err)
	}
	if _, err := readVerifiedBlob(dir, hash); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, hash)
	if runtime.GOOS != "windows" {
		for _, entry := range []string{path, dir} {
			info, err := os.Lstat(entry)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(entry, info.Mode().Perm()|0o044); err != nil {
				t.Fatal(err)
			}
			if _, err := readVerifiedBlob(dir, hash); err == nil || !strings.Contains(err.Error(), "private") {
				t.Fatalf("non-private entry: %v", err)
			}
			if err := os.Chmod(entry, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readVerifiedBlob(dir, hash); err == nil || !strings.Contains(err.Error(), "digest verification") {
		t.Fatalf("corrupted blob: %v", err)
	}
}

// The fourth successful sync displaces the oldest complete snapshot. Even
// when it is older, interrupted work is neither a slot nor abandoned staging.
func TestSnapshotPruneKeepsInterrupted(t *testing.T) {
	root := t.TempDir()
	catalog := filepath.Join(root, snapshotsDir)
	for i, id := range []string{"snap-000001-interrupted", "snap-000002-oldest", "snap-000003-three", "snap-000004-four", "snap-000005-five"} {
		dir := filepath.Join(catalog, id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		source := fileSnap{Kind: "file", RelPath: "a", SHA256: digest([]byte("new"))}
		absent := fileSnap{Kind: "absent"}
		entry := snapshotEntry{Path: "a", Source: source, PostSource: source, Home: absent, PostHome: absent}
		m := snapshotManifest{
			Version: snapshotVersion, ID: id, Seq: uint64(i + 1), Status: snapStatusComplete,
			HomeRoot: root, Checkout: root, Entries: map[string]snapshotEntry{"a": entry},
		}
		if i == 0 {
			m.Status = snapStatusInProgress
		}
		if err := writeManifestAtomic(dir, m); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneSnapshots(root, defaultSnapshotLimit); err != nil {
		t.Fatal(err)
	}
	retained, err := loadSnapshots(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(retained) != 4 {
		t.Fatalf("retained %d snapshots", len(retained))
	}
	for i, seq := range []uint64{5, 4, 3, 1} {
		if retained[i].manifest.Seq != seq {
			t.Errorf("snapshot %d has sequence %d", i, retained[i].manifest.Seq)
		}
	}
}

func TestSnapshotEffectiveSourceOverlap(t *testing.T) {
	f := setup(t)
	cfg, err := f.config()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(f.dest, "data", "checkout")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(f.src, "root")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink permission: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(f.dest, "alias")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(f.src, ".chezmoiroot"), "root\n")
	for _, path := range []string{"data", "data/checkout", "data/checkout/file", "alias/file"} {
		if err := f.checkSnapshotOverlap(cfg, []string{path}); err == nil || !strings.Contains(err.Error(), "overlaps") {
			t.Errorf("missed overlap for %q: %v", path, err)
		}
	}
	if err := f.checkSnapshotOverlap(cfg, []string{"data/checkout-other/file"}); err != nil {
		t.Fatal(err)
	}
}
