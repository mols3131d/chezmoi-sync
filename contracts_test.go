package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSyncContracts(t *testing.T) {
	bin := buildCLI(t)
	t.Run("C5 status accepts unchanged paths", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "clean", "pending")
		save(t, s.src, "pending", "after\n")
		for _, paths := range [][]string{{"clean"}, {"clean", "pending"}, {"pending", "clean"}} {
			t.Run(strings.Join(paths, "+"), func(t *testing.T) {
				r := s.json(t, append([]string{"status"}, paths...)...)
				r.expect(t, false, "")
				if len(paths) == 1 {
					r.plan(t)
				} else {
					r.plan(t, "apply pending")
				}
			})
		}
	})
	for _, attr := range []string{"private_", "executable_"} {
		t.Run("F01 preserve "+attr+"change", func(t *testing.T) {
			requireUnix(t)
			s := newSandbox(t, bin)
			save(t, s.home, ".config/chezmoi/chezmoi.toml", "umask = 18\n")
			s.baseline(t, "foo")
			target := filepath.Join(s.home, "foo")
			if mode(t, target) != 0o644 {
				t.Fatal("fixture needs an initial 0644 file")
			}
			if err := os.Rename(filepath.Join(s.src, "foo"), filepath.Join(s.src, attr+"foo")); err != nil {
				t.Fatal(err)
			}
			save(t, s.home, "foo", "home edit\n")
			s.json(t, "sync", "--dry-run").expect(t, false, "review required")
			r := s.json(t, "sync", "--apply")
			checkFile(t, s.src, attr+"foo", "before\n")
			checkFile(t, s.home, "foo", "home edit\n")
			if mode(t, target) != 0o644 {
				t.Error("unexpected home mode change")
			}
			r.expect(t, false, "review required")
			r.plan(t, "review foo")
		})
	}
	for _, tc := range []struct {
		path, condition string
		checked         bool
		failure         string
	}{
		{"subdir/test", `stat (joinPath .chezmoi.homeDir "subdir")`, true, "changed since planning"},
		{"example", `ne .chezmoi.command "cat"`, false, "inconsistent rendering"},
		{"live", `and (eq .chezmoi.command "apply") (not (has "--dry-run" .chezmoi.args))`, true, ""},
	} {
		t.Run("F02 scanned rendering "+tc.path, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, tc.path+".tmpl", "{{ if "+tc.condition+" }}"+marker+"{{ else }}safe{{ end }}")
			if s.tool(t, "chezmoi", "cat", "--", filepath.Join(s.home, tc.path)) != "safe" {
				t.Fatal("precondition: cat must render safe")
			}
			watched := s.probe(t, "observe")
			watched.env = append(watched.env, "TEST_SYNC_WATCH_TARGET="+filepath.Join(s.home, tc.path))
			r := watched.json(t, "sync", "--apply")
			if strings.Contains(watched.calls(t), "unscanned content") {
				t.Error("apply wrote the blocked marker before verification")
			}
			var applied []string
			if tc.failure == "" {
				applied = []string{tc.path}
			}
			r.expect(t, tc.checked, tc.failure, applied...)
			if data, err := os.ReadFile(filepath.Join(s.home, tc.path)); err == nil {
				if string(data) != "safe" {
					t.Error("unscanned output reached the destination")
				}
			} else if !os.IsNotExist(err) || r.Error == "" {
				t.Fatalf("missing output without a rejection: %v", err)
			}
		})
	}
	t.Run("template edited at home", func(t *testing.T) {
		s := newSandbox(t, bin)
		const template = `{{ "original" }}`
		save(t, s.src, "config.tmpl", template)
		s.tool(t, "chezmoi", "apply")
		before := s.entryState(t, "config")
		if before == "" {
			t.Fatal("missing initial template baseline")
		}
		save(t, s.home, "config", "local edit\n")

		r := s.json(t, "sync", "--apply", "config")
		r.expect(t, false, "review required")
		r.plan(t, "review config")
		checkFile(t, s.src, "config.tmpl", template)
		wantMissing(t, s.src, "config")
		checkFile(t, s.home, "config", "local edit\n")
		if s.entryState(t, "config") != before {
			t.Error("recorded a baseline for the unresolved template edit")
		}
	})
	t.Run("selected capture under an exact directory", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		s.baseline(t, "exact_cfg/a", "exact_cfg/b")
		save(t, s.home, "cfg/a", "selected\n")
		save(t, s.home, "cfg/b", marker)
		save(t, s.src, "exact_cfg/b", "conflicting edit\n")
		save(t, s.home, "cfg/new", "local only\n")
		before := s.entryState(t, "cfg/b")
		if before == "" || s.entryState(t, "cfg/new") != "" {
			t.Fatal("expected a baseline for b and none for new")
		}
		s.json(t, "status", "cfg/a", "cfg/b").plan(t, "re-add cfg/a", "review cfg/b")

		// Even a non-recursive chezmoi re-add of a single child can
		// capture other files from an exact_ parent.
		watched := s.probe(t, "observe")
		watched.env = append(watched.env, "TEST_SYNC_WATCH_TARGET="+filepath.Join(s.src, "exact_cfg", "b"))
		watched.json(t, "sync", "--apply", "cfg/a").expect(t, true, "", "cfg/a")
		if strings.Contains(watched.calls(t), "unscanned content") {
			t.Error("captured the unselected home edit before verification")
		}
		checkFile(t, s.src, "exact_cfg/a", "selected\n")
		checkFile(t, s.src, "exact_cfg/b", "conflicting edit\n")
		checkFile(t, s.home, "cfg/b", marker)
		checkFile(t, s.home, "cfg/new", "local only\n")
		wantMissing(t, s.src, "exact_cfg/new")
		if s.entryState(t, "cfg/b") != before || s.entryState(t, "cfg/new") != "" {
			t.Error("changed an unselected baseline")
		}
	})
	for _, command := range []string{"update", "sync"} {
		t.Run("F03 inherited Git environment "+command, func(t *testing.T) {
			a, b := newSandbox(t, bin), newSandbox(t, bin)
			for _, s := range []sandbox{a, b} {
				s.baseline(t, "file")
				s.initGit(t)
				s.git(t, "branch", "--track", "local", "shared")
				save(t, s.src, "file", "incoming\n")
				s.git(t, "commit", "-am", "incoming")
				s.git(t, "switch", "local")
			}
			if command == "sync" {
				b.git(t, "merge", "--ff-only", "shared")
				save(t, a.home, "file", "edited\n")
			}
			before := b.git(t, "rev-parse", "HEAD")
			index := b.git(t, "ls-files", "--stage")
			contents := b.git(t, "show", "HEAD:file")
			// Inject only into the CLI. Observe both repositories independently.
			caller := a
			caller.env = append(caller.env, "GIT_DIR="+filepath.Join(b.src, ".git"), "GIT_WORK_TREE="+b.src)
			if command == "sync" {
				caller.json(t, "sync", "--dry-run").expect(t, false, "behind")
				result := caller.json(t, "sync", "--apply")
				result.expect(t, false, "behind")
				checkFile(t, a.src, "file", "before\n")
				checkFile(t, a.home, "file", "edited\n")
				if result.Error == "" || len(result.Applied) != 0 {
					t.Error("sync accepted a stale source")
				}
			} else {
				caller.json(t, "update").expect(t, false, "")
				if a.git(t, "rev-parse", "HEAD") != a.git(t, "rev-parse", "shared") {
					t.Error("update reported success while the source stayed behind")
				}
			}
			if b.git(t, "rev-parse", "HEAD") != before || b.git(t, "ls-files", "--stage") != index {
				t.Error("changed a different repository")
			}
			checkFile(t, b.src, "file", contents+"\n")
		})
	}
	t.Run("F04 changed config must not commit", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		s.baseline(t, "z")
		save(t, s.home, "z", "edited\n")
		save(t, s.src, "dot_config/chezmoi/chezmoi.toml", "[git]\nautoAdd = true\nautoCommit = true\n")
		s.initGit(t)
		head, index := s.git(t, "rev-parse", "HEAD"), s.git(t, "ls-files", "--stage")
		r := s.json(t, "sync", "--apply")
		if s.git(t, "rev-parse", "HEAD") != head || s.git(t, "ls-files", "--stage") != index {
			t.Error("settings deployed during sync changed HEAD or staged files")
		}
		r.expect(t, false, "review required for changes to the chezmoi config")
		checkFile(t, s.src, "z", "before\n")
		checkFile(t, s.home, "z", "edited\n")
		wantMissing(t, s.home, ".config/chezmoi/chezmoi.toml")
		if supportsReplacement {
			s.json(t, "sync", "--apply", "z").expect(t, true, "", "z")
			checkFile(t, s.src, "z", "edited\n")
		} else {
			s.json(t, "sync", "--apply", "z").expect(t, true, "unsupported operation")
			checkFile(t, s.src, "z", "before\n")
		}
		if s.git(t, "rev-parse", "HEAD") != head || s.git(t, "ls-files", "--stage") != index {
			t.Fatal("ordinary capture changed HEAD or staged files")
		}
	})
	for _, args := range [][]string{{"status"}, {"sync"}, {"sync", "--dry-run"}, {"sync", "--apply"}, {"update"}} {
		for _, other := range []string{"unrelated template", "external", "modify"} {
			if args[0] == "update" && other == "unrelated template" {
				continue // update refreshes the whole plan.
			}
			t.Run("F05 "+strings.Join(args, " ")+" "+other, func(t *testing.T) {
				s := newSandbox(t, bin)
				save(t, s.src, "chosen", "pending")
				if args[0] == "update" {
					s.initGit(t)
					s.git(t, "branch", "--track", "local", "shared")
				}
				var requests atomic.Int32
				switch other {
				case "unrelated template":
					save(t, s.src, "broken.tmpl", "{{ .missing }}")
				case "external":
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						requests.Add(1)
						fmt.Fprint(w, "sample")
					}))
					defer server.Close()
					save(t, s.src, ".chezmoiexternal.toml", fmt.Sprintf("[other]\ntype='file'\nurl='%s/sample'\n", server.URL))
				case "modify":
					requireUnix(t)
					save(t, s.src, "modify_other", "#!/bin/sh\necho ran >> \"$HOME/observed\"\ncat\n")
				}
				if args[0] == "update" {
					s.git(t, "add", ".")
					s.git(t, "commit", "-m", "add unrelated entry")
					s.git(t, "switch", "local")
					r := s.json(t, "update")
					r.expect(t, false, "")
					r.plan(t, "apply chosen", "review other")
					if s.git(t, "rev-parse", "HEAD") != s.git(t, "rev-parse", "shared") {
						t.Fatal("update did not pull the entry")
					}
				} else {
					r := s.json(t, append(args, "chosen")...)
					if len(args) == 2 && args[1] == "--apply" {
						r.expect(t, true, "", "chosen")
						checkFile(t, s.home, "chosen", "pending")
					} else {
						r.expect(t, args[0] == "sync", "")
						wantMissing(t, s.home, "chosen")
					}
					r.plan(t, "apply chosen")
				}
				wantMissing(t, s.home, "observed")
				wantMissing(t, s.home, "other")
				if requests.Load() != 0 {
					t.Error("downloaded an unselected external file")
				}
				if err := filepath.WalkDir(filepath.Join(s.root, "cache"), func(path string, entry os.DirEntry, err error) error {
					if os.IsNotExist(err) {
						return nil
					}
					if err != nil {
						return err
					}
					if !entry.IsDir() {
						t.Errorf("created cache file %q", entry.Name())
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
	t.Run("F06 private parent", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		parent := filepath.Join(s.home, ".existing")
		if err := os.Mkdir(parent, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(parent, 0o755); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, "private_dot_existing/test", "private data")
		watched := s.probe(t, "observe")
		r := watched.json(t, "sync", "--apply", ".existing/test")
		r.expect(t, false, "unsafe parent permissions")
		wantMissing(t, parent, "test")
		if strings.Contains(watched.calls(t), "unprotected parent") {
			t.Error("parent was not private at the time of apply")
		}
		if _, err := os.Stat(filepath.Join(parent, "test")); err == nil {
			if mode(t, parent) != 0o700 {
				t.Error("wrote a file under an insufficiently protected parent")
			}
		} else if !os.IsNotExist(err) || r.Error == "" {
			t.Fatalf("expected safe rejection, got %v", err)
		}
	})
	for _, direction := range []string{"apply", "re-add"} {
		for _, target := range []string{"file", "new/file"} {
			t.Run("F06 root mode "+direction+" "+target, func(t *testing.T) {
				requireUnix(t)
				s := newSandbox(t, bin)
				root := s.home
				if direction == "re-add" {
					s.baseline(t, target)
					save(t, s.home, target, "private edit\n")
					root = s.src
				} else {
					save(t, s.src, target, "private edit\n")
				}
				if err := os.Chmod(root, 0o700); err != nil {
					t.Fatal(err)
				}
				probe := s.probe(t, "change-root-mode")
				probe.env = append(probe.env, "TEST_SYNC_ROOT="+root)
				result := probe.json(t, "sync", "--apply", target)
				if !strings.Contains(probe.calls(t), "root changed") || mode(t, root) != 0o755 {
					t.Fatal("test did not change the root mode")
				}
				if result.Error == "" || !slices.Equal(result.Failed, []string{target}) || len(result.Applied) != 0 {
					t.Fatalf("did not reject a changed root: %+v", result)
				}
				if direction == "re-add" {
					checkFile(t, s.src, target, "before\n")
				} else {
					wantMissing(t, s.home, strings.Split(target, "/")[0])
				}
			})
		}
	}
	t.Run("F06 parent before write", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "new/data", "data")
		probe := s.probe(t, "early-parent")
		r := probe.json(t, "sync", "--apply")
		checkFile(t, s.home, "new/other", "private\n")
		if r.Error == "" || !slices.Equal(r.Failed, []string{"new/data"}) {
			t.Fatalf("did not stop on a concurrent creation: %+v", r)
		}
		wantMissing(t, s.home, "new/data")
	})
	for _, kind := range []string{"shared", "existing"} {
		for _, change := range []string{"swap", "same", "chmod"} {
			t.Run("F06 changed parent "+kind+" "+change, func(t *testing.T) {
				if change == "chmod" {
					requireUnix(t)
				}
				s := newSandbox(t, bin)
				if kind == "shared" {
					save(t, s.src, "private_vault/a", "first")
				} else if err := os.Mkdir(filepath.Join(s.home, "vault"), 0o700); err != nil {
					t.Fatal(err)
				}
				save(t, s.src, "private_vault/b", "second")
				probe := s.probe(t, "change-parent-"+change)
				result := probe.json(t, "sync", "--apply")
				if !strings.Contains(probe.calls(t), "parent changed") {
					t.Fatal("test did not change the parent")
				}
				wantMissing(t, s.home, "vault/b")
				if result.Error == "" || !slices.Equal(result.Failed, []string{"vault/b"}) || len(result.Applied) != 0 {
					t.Fatalf("did not reject a changed parent: %+v", result)
				}
				if kind == "shared" {
					parent := "vault.saved"
					if change == "chmod" {
						parent = "vault"
					}
					checkFile(t, s.home, parent+"/a", "first")
					if !slices.Equal(result.Unverified, []string{"vault/a"}) {
						t.Fatalf("missing unverified first file: %+v", result)
					}
				}
			})
		}
	}
	t.Run("F06 shared parent", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "new/a", "first")
		save(t, s.src, "new/sub/b", "second")
		save(t, s.src, "new/sub/c", "third")
		s.json(t, "sync", "--apply").expect(t, true, "", "new/a", "new/sub/b", "new/sub/c")
		s.json(t, "status").plan(t)
	})
	t.Run("F06 concurrent private parent", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		save(t, s.src, "new/data", "data")
		// Use a public target mode even under a restrictive test umask.
		save(t, s.home, ".config/chezmoi/chezmoi.toml", "umask = 18\n")
		probe := s.probe(t, "create-parent")
		r := probe.json(t, "sync", "--apply")
		if !strings.Contains(probe.calls(t), "created private parent") {
			t.Fatal("test did not create a private parent")
		}
		checkFile(t, s.home, "new/other", "private\n")
		if got := mode(t, filepath.Join(s.home, "new")); got != 0o700 {
			t.Fatalf("changed permissions on a concurrent parent to %o", got)
		}
		if r.Error == "" || !slices.Equal(r.Failed, []string{"new/data"}) {
			t.Fatalf("did not stop on a concurrent creation: %+v", r)
		}
		wantMissing(t, s.home, "new/data")
	})
	t.Run("F06 new private parent", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		save(t, s.src, "private_dot_new/data", "private")
		s.json(t, "sync", "--dry-run").expect(t, true, "")
		wantMissing(t, s.home, ".new")
		s.json(t, "sync", "--apply").expect(t, true, "", ".new/data")
		checkFile(t, s.home, ".new/data", "private")
		if mode(t, filepath.Join(s.home, ".new")) != 0o700 {
			t.Fatal("new parent is not private")
		}
	})
	t.Run("F06 parent baseline", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "private_new/sub/file", "data")
		s.json(t, "sync", "--apply").expect(t, true, "", "new/sub/file")
		s.json(t, "status").plan(t)
		checkFile(t, s.home, "new/sub/file", "data")
		// A later deletion of a directory created by sync is a conflict,
		// even when a new child has no baseline of its own.
		if err := os.Rename(filepath.Join(s.home, "new", "sub"), filepath.Join(s.root, "removed")); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, "private_new/sub/other", "next")
		s.json(t, "sync", "--apply", "new/sub/other").expect(t, false, "chezmoi apply")
		wantMissing(t, s.home, "new/sub")
	})
	for _, flag := range []string{"--dry-run", "--apply"} {
		t.Run("F06 deleted parent conflict "+flag, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.baseline(t, "a", "sub/old")
			if err := os.Rename(filepath.Join(s.home, "sub"), filepath.Join(s.root, "removed")); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(filepath.Join(s.src, "sub", "old"), filepath.Join(s.src, "sub", "new")); err != nil {
				t.Fatal(err)
			}
			save(t, s.src, "a", "after\n")
			r := s.json(t, "sync", flag)
			r.expect(t, false, "chezmoi apply")
			if !strings.Contains(r.Error, "sub/new") {
				t.Fatalf("wrong failing path: %q", r.Error)
			}
			checkFile(t, s.home, "a", "before\n")
			wantMissing(t, s.home, "sub")
			wantMissing(t, s.home, "sub/new")
		})
	}
	t.Run("F07 reject corrupt private re-add", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "example")
		before := s.entryState(t, "example")
		save(t, s.home, "example", "edited\n")
		probe := s.probe(t, "corrupt-capture")
		probe.env = append(probe.env, "TEST_SYNC_WATCH_TARGET="+filepath.Join(s.src, "example"))
		r := probe.json(t, "sync", "--apply")
		calls := probe.calls(t)
		if !strings.Contains(calls, "corrupted private capture") {
			t.Fatal("did not exercise the private re-add output check")
		}
		if strings.Contains(calls, "unscanned content") || strings.Contains(calls, "state set") {
			t.Error("published unchecked bytes or wrote the live baseline")
		}
		checkFile(t, s.src, "example", "before\n")
		checkFile(t, s.home, "example", "edited\n")
		if before == "" || s.entryState(t, "example") != before {
			t.Error("expected the original baseline to remain intact")
		}
		r.expect(t, true, "re-add did not preserve the scanned bytes")
	})
	for _, side := range []string{"home", "source"} {
		t.Run("F07 save during re-add "+side, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.baseline(t, "example")
			save(t, s.home, "example", "edited\n")
			dir, edit, wantHome, wantSource := s.src, "late edit\n", "edited\n", "late edit\n"
			if side == "home" {
				dir, edit, wantHome, wantSource = s.home, marker, marker, "before\n"
			}
			save(t, s.root, "calls.edit", edit)
			target := filepath.Join(dir, "example")
			if err := os.Chmod(filepath.Join(s.root, "calls.edit"), mode(t, target)); err != nil {
				t.Fatal(err)
			}
			s = s.probe(t, "edit")
			s.env = append(s.env, "TEST_SYNC_EDIT_TARGET="+target, "TEST_SYNC_WATCH_TARGET="+filepath.Join(s.src, "example"))
			r := s.json(t, "sync", "--apply")
			if strings.Contains(s.calls(t), "unscanned content") {
				t.Error("unscanned content reached the source before verification")
			}
			if !strings.Contains(s.calls(t), "re-add\n") {
				t.Fatal("did not reach the concurrent save")
			}
			if _, err := os.Stat(filepath.Join(s.root, "calls.edit")); !os.IsNotExist(err) {
				t.Fatal("edit not injected")
			}
			checkFile(t, s.home, "example", wantHome)
			checkFile(t, s.src, "example", wantSource)
			if r.Error == "" || len(r.Applied) > 0 {
				t.Error("reported a verified capture after a concurrent edit")
			}
		})
	}
}

func requireUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission, shell or config layout")
	}
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func wantMissing(t *testing.T, root, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
		t.Fatalf("%s should be absent: %v", name, err)
	}
}

func TestEmptyCapture(t *testing.T) {
	bin := buildCLI(t)
	for _, body := range []string{"", " \n"} {
		for _, source := range []string{"example", "empty_example"} {
			t.Run(fmt.Sprintf("%s/%d", source, len(body)), func(t *testing.T) {
				s := newSandbox(t, bin)
				s.baseline(t, source, "a")
				save(t, s.src, "a", "other")
				save(t, s.home, "example", body)
				r := s.json(t, "sync", "--apply")
				checkFile(t, s.home, "example", body)
				if source == "example" {
					r.expect(t, false, "review required")
					r.plan(t, "apply a", "review example")
					checkFile(t, s.home, "a", "before\n")
					checkFile(t, s.src, source, "before\n")
				} else if !supportsReplacement {
					r.expect(t, true, "unsupported operation")
					checkFile(t, s.src, source, "before\n")
				} else {
					r.expect(t, true, "", "a", "example")
					checkFile(t, s.src, source, body)
					s.json(t, "status").plan(t)
				}
			})
		}
	}
}

func TestAlternateConfigFormat(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	save(t, s.src, "dot_config/chezmoi/chezmoi.jsonc", `{"git":{"autoAdd":true,"autoCommit":true}}`)
	s.json(t, "sync", "--apply").expect(t, false, "review required")
	wantMissing(t, s.home, ".config/chezmoi/chezmoi.jsonc")
}

func TestCheckoutReplacedDuringCapture(t *testing.T) {
	requireUnix(t)
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "example")
	save(t, s.home, "example", "edited\n")
	save(t, s.root, "calls.other/example", "before\n")
	s = s.probe(t, "move-root")
	s.env = append(s.env, "TEST_SYNC_SOURCE="+s.src)
	r := s.json(t, "sync", "--apply")
	checkFile(t, s.root, "calls.saved/example", "before\n")
	checkFile(t, s.root, "calls.other/example", "before\n")
	checkFile(t, s.home, "example", "edited\n")
	r.expect(t, true, "changed since planning")
}

func TestSourceSubdirectory(t *testing.T) {
	bin := buildCLI(t)
	for _, kind := range []string{"file", "archive"} {
		t.Run(kind, func(t *testing.T) {
			s := newSandbox(t, bin)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))
			defer server.Close()
			save(t, s.src, ".chezmoiroot", ".src\n")
			save(t, s.src, ".src/chosen", "pending")
			save(t, s.src, ".src/.chezmoiexternal.toml", fmt.Sprintf("[other]\ntype='%s'\nurl='%s/archive.tar.gz'\n", kind, server.URL))
			r := s.json(t, "status", "chosen")
			if requests.Load() != 0 {
				t.Error("discovery downloaded an unrelated external")
			}
			if kind == "archive" {
				r.expect(t, false, "external manifest")
			} else {
				r.expect(t, false, "")
				r.plan(t, "apply chosen")
			}
		})
	}
}
