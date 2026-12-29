package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

// Verify what the real CLI asks the user to approve, including changes
// outside the original sync selection. Action order is immaterial.
func (s sandbox) previewRestore(t *testing.T, selector string, want ...restoreAction) string {
	t.Helper()
	r := s.json(t, "restore", selector)
	r.expect(t, true, "")
	if r.RestoreID == "" || r.RestoreApplied {
		t.Fatalf("expected a preview with a snapshot ID, got %+v", r)
	}
	var later []string
	for _, action := range want {
		if !slices.Contains(r.Restore, action) {
			t.Errorf("missing restore action %+v in %+v", action, r.Restore)
		}
		if action.LaterEdit {
			later = append(later, action.Path)
		}
	}
	slices.Sort(later)
	slices.Sort(r.LaterEdits)
	if len(r.Restore) != len(want) || !slices.Equal(r.LaterEdits, later) {
		t.Errorf("want actions %+v and later edits %v, got %+v and %v", want, later, r.Restore, r.LaterEdits)
	}
	return r.RestoreID
}

func TestRestore(t *testing.T) {
	bin := buildCLI(t)
	checkBaseline := func(t *testing.T, current, original string) {
		t.Helper()
		// get-bucket sorts JSON keys differently from state get.
		var got, want map[string]any
		if json.Unmarshal([]byte(original), &want) != nil || json.Unmarshal([]byte(current), &got) != nil || !reflect.DeepEqual(got, want) {
			t.Error("original baseline was not restored")
		}
	}
	for _, direction := range []string{"apply", "re-add"} {
		t.Run(direction, func(t *testing.T) {
			requireReplacement(t)
			t.Parallel()
			s := newSandbox(t, bin)
			s.baseline(t, "a", "b")
			original := s.entryState(t, "a")
			edited := s.src
			if direction == "re-add" {
				edited = s.home
			}
			save(t, edited, "a", "edited\n")
			s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
			save(t, s.home, "b", "later\n")
			a := restoreAction{Path: "a", Home: "replace", Baseline: "set"}
			if direction == "re-add" {
				a.Home, a.Source = "", "replace"
			}
			id := s.previewRestore(t, "1", a, restoreAction{Path: "b", Home: "replace", LaterEdit: true})
			s.json(t, "restore", "--apply", id).expect(t, true, "later edits")
			checkFile(t, s.home, "b", "later\n")
			save(t, s.home, "b", "after preview\n")
			s.json(t, "restore", "--apply", "--force", id).expect(t, false, "changed after restore preview")
			checkFile(t, s.home, "a", "edited\n")
			checkFile(t, s.src, "a", "edited\n")
			checkFile(t, s.home, "b", "after preview\n")
			wantMissing(t, s.home, ".chezmoi-sync/active")
			s.json(t, "restore", id).expect(t, true, "")
			s.json(t, "restore", "--apply", "--force", id).expect(t, true, "")
			checkFile(t, s.home, "b", "before\n")
			checkFile(t, edited, "a", "edited\n")
			checkBaseline(t, s.entryState(t, "a"), original)
			s.json(t, "status").plan(t, direction+" a")
			wantMissing(t, s.home, ".chezmoi-sync/active")
		})
	}
	t.Run("unselected source edit", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "b")
		save(t, s.src, "a", "new\n")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		save(t, s.src, "b", "later\n")
		baseA, baseB := s.entryState(t, "a"), s.entryState(t, "b")
		id := s.previewRestore(t, "1",
			restoreAction{Path: "a", Home: "remove", Baseline: "delete"},
			restoreAction{Path: "b", Source: "replace", LaterEdit: true})
		s.json(t, "restore", "--apply", id).expect(t, true, "later edits")
		checkFile(t, s.src, "b", "later\n")
		checkFile(t, s.home, "b", "before\n")
		checkFile(t, s.home, "a", "new\n")
		checkFile(t, s.src, "a", "new\n")
		if s.entryState(t, "a") != baseA || s.entryState(t, "b") != baseB {
			t.Fatal("refused restore changed a baseline")
		}
		wantMissing(t, s.home, ".chezmoi-sync/active")
		s.json(t, "restore", "--apply", "--force", id).expect(t, true, "")
		checkFile(t, s.src, "b", "before\n")
		wantMissing(t, s.home, "a")
	})
	t.Run("rotation and standalone restore", func(t *testing.T) {
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "cfg/a", "first\n")
		s.initGit(t)
		head := s.git(t, "rev-parse", "HEAD")
		s.json(t, "sync", "--apply").expect(t, true, "", "cfg/a")
		s.json(t, "restore", "--apply", "--force", "1").expect(t, false, "preview")
		s.json(t, "restore", "1").expect(t, true, "")
		save(t, s.src, "cfg/a", "second\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "cfg/a")
		s.json(t, "restore", "--apply", "--force", "1").expect(t, false, "preview")
		checkFile(t, s.home, "cfg/a", "second\n")
		save(t, s.src, "new", "not captured\n")
		save(t, s.home, "other", "unmanaged\n")
		s.previewRestore(t, "2",
			restoreAction{Path: "cfg", Home: "rmdir-if-empty", Baseline: "delete"},
			restoreAction{Path: "cfg/a", Home: "remove", Source: "replace", Baseline: "delete", LaterEdit: true})
		s.json(t, "restore", "--apply", "--force", "2").expect(t, true, "")
		wantMissing(t, s.home, "cfg")
		checkFile(t, s.src, "cfg/a", "first\n")
		checkFile(t, s.src, "new", "not captured\n")
		checkFile(t, s.home, "other", "unmanaged\n")
		if s.git(t, "rev-parse", "HEAD") != head {
			t.Error("Git history changed")
		}
		if s.entryState(t, "cfg/a") != "" || s.entryState(t, "cfg") != "" {
			t.Fatal("file or parent baseline not deleted")
		}
		s.json(t, "status", "cfg/a").plan(t, "apply cfg/a")
	})
	t.Run("preserve nonempty parent", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "cfg/a", "first\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "cfg/a")
		save(t, s.home, "cfg/local", "unmanaged\n")
		id := s.previewRestore(t, "1",
			restoreAction{Path: "cfg", Home: "rmdir-if-empty", Baseline: "delete"},
			restoreAction{Path: "cfg/a", Home: "remove", Baseline: "delete"})
		s.json(t, "restore", "--apply", id).expect(t, true, "")
		checkFile(t, s.home, "cfg/local", "unmanaged\n")
		wantMissing(t, s.home, "cfg/a")
		if s.entryState(t, "cfg/a") != "" || s.entryState(t, "cfg") != "" {
			t.Fatal("file or parent baseline not deleted")
		}
		wantMissing(t, s.home, ".chezmoi-sync/active")
	})
	t.Run("interrupted restore", func(t *testing.T) {
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "a")
		save(t, s.src, "a", "second\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "a")
		s.json(t, "restore", "1").expect(t, true, "")
		s.probe(t, "fail-state").json(t, "restore", "--apply", "1").expect(t, true, "chezmoi state")
		checkFile(t, s.home, "a", "before\n")
		s.json(t, "sync", "--apply").expect(t, false, "interrupted restore")
		s.json(t, "restore", "active").expect(t, true, "")
		s.json(t, "restore", "--apply", "active").expect(t, true, "")
		checkFile(t, s.home, "a", "second\n")
		s.json(t, "status").plan(t)
		wantMissing(t, s.home, ".chezmoi-sync/active")
	})
	t.Run("retry interrupted restore by original ID", func(t *testing.T) {
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "a")
		original := s.entryState(t, "a")
		save(t, s.src, "a", "second\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "a")
		id := s.previewRestore(t, "1", restoreAction{Path: "a", Home: "replace", Baseline: "set"})
		s.probe(t, "fail-state").json(t, "restore", "--apply", id).expect(t, true, "chezmoi state")
		checkFile(t, s.home, "a", "before\n")
		if _, err := os.Stat(filepath.Join(s.home, ".chezmoi-sync", "active")); err != nil {
			t.Fatal(err)
		}
		s.previewRestore(t, id, restoreAction{Path: "a", Baseline: "set"})
		s.json(t, "restore", "--apply", id).expect(t, true, "")
		checkFile(t, s.home, "a", "before\n")
		checkFile(t, s.src, "a", "second\n")
		checkBaseline(t, s.entryState(t, "a"), original)
		wantMissing(t, s.home, ".chezmoi-sync/active")
		r := s.json(t, "status")
		r.expect(t, false, "")
		r.plan(t, "apply a")
	})
	t.Run("active removes parents created by interrupted restore", func(t *testing.T) {
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "cfg/a")
		save(t, s.src, "cfg/a", "second\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "cfg/a")
		if err := os.Remove(filepath.Join(s.home, "cfg", "a")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(s.home, "cfg")); err != nil {
			t.Fatal(err)
		}
		s.json(t, "restore", "1").expect(t, true, "")
		s.probe(t, "fail-state").json(t, "restore", "--apply", "--force", "1").expect(t, true, "chezmoi state")
		checkFile(t, s.home, "cfg/a", "before\n")
		s.json(t, "restore", "active").expect(t, true, "")
		s.json(t, "restore", "--apply", "active").expect(t, true, "")
		wantMissing(t, s.home, "cfg")
		wantMissing(t, s.home, ".chezmoi-sync/active")
	})
	t.Run("deleted and remapped source", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "dot_a", "first\n")
		s.json(t, "sync", "--apply").expect(t, true, "", ".a")
		if err := os.Rename(filepath.Join(s.src, "dot_a"), filepath.Join(s.src, "private_dot_a")); err != nil {
			t.Fatal(err)
		}
		s.json(t, "restore", "1").expect(t, false, "mapping changed")
		if err := os.Remove(filepath.Join(s.src, "private_dot_a")); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, ".chezmoiexternal.toml", "[\".a\"]\ntype=\"file\"\nurl=\"https://example.invalid/file\"\n")
		s.json(t, "restore", "1").expect(t, false, "mapping changed")
		checkFile(t, s.home, ".a", "first\n")
		if err := os.Remove(filepath.Join(s.src, ".chezmoiexternal.toml")); err != nil {
			t.Fatal(err)
		}
		s.previewRestore(t, "1", restoreAction{Path: ".a", Home: "remove", Source: "create", Baseline: "delete", LaterEdit: true})
		s.json(t, "restore", "--apply", "--force", "1").expect(t, true, "")
		checkFile(t, s.src, "dot_a", "first\n")
		wantMissing(t, s.home, ".a")
	})
	t.Run("missing unwritable parent stops whole batch", func(t *testing.T) {
		requireUnix(t)
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "a", "z/b")
		z := filepath.Join(s.home, "z")
		if err := os.Chmod(z, 0o500); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, "a", "after\n")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		base := s.entryState(t, "a")
		if err := os.Chmod(z, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(z); err != nil {
			t.Fatal(err)
		}

		preview := s.json(t, "restore", "1")
		confirmation := s.json(t, "restore", "--apply", "--force", "1")
		checkFile(t, s.home, "a", "after\n")
		if s.entryState(t, "a") != base {
			t.Error("changed earlier baseline before verifying all parent modes")
		}
		wantMissing(t, s.home, "z")
		wantMissing(t, s.home, ".chezmoi-sync/active")
		preview.expect(t, false, "planned parent")
		confirmation.expect(t, false, "planned parent")
	})
	t.Run("raw link and private file", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("requires symlink creation privileges")
		}
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "symlink_link", "target")
		save(t, s.src, "private_secret", "original\n")
		save(t, s.home, "secret", "private\n")
		save(t, s.home, "target", "other\n")
		link := filepath.Join(s.home, "link")
		absolute := filepath.Join(s.home, "target")
		if err := os.Symlink(absolute, link); err != nil {
			t.Fatal(err)
		}
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("secret", link); err != nil {
			t.Fatal(err)
		}
		save(t, s.home, "secret", "later\n")
		if err := os.Chmod(filepath.Join(s.home, "secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		s.json(t, "restore", "1").expect(t, true, "")
		s.json(t, "restore", "--apply", "--force", "1").expect(t, true, "")
		if target, err := os.Readlink(link); err != nil || target != absolute {
			t.Fatalf("expected raw link target, got %q (%v)", target, err)
		}
		checkFile(t, s.home, "target", "other\n")
		checkFile(t, s.home, "secret", "private\n")
		if mode(t, filepath.Join(s.home, "secret")) != 0o600 {
			t.Error("restore did not reinstate private file mode")
		}
	})
	t.Run("corrupt unselected blob", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "b", "second\n")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		s.json(t, "restore", "1").expect(t, true, "")
		dir := filepath.Join(s.home, ".chezmoi-sync", "snapshots", snapshotIDs(t, s)[0], "blobs")
		blobs, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range blobs {
			data, err := os.ReadFile(filepath.Join(dir, b.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if string(data) == "second\n" {
				save(t, dir, b.Name(), "corrupt\n")
			}
		}
		s.json(t, "restore", "--apply", "--force", "1").expect(t, false, "digest verification")
		checkFile(t, s.home, "a", "first\n")
		wantMissing(t, s.home, ".chezmoi-sync/active")
	})
}
