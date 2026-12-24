//go:build contracts

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// Open contracts assert the desired behavior. Move each case into the normal
// suite with its product fix, keeping the same assertions.
func TestOpenContracts(t *testing.T) {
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
			s.baseline(t, "foo")
			target := filepath.Join(s.home, "foo")
			if mode(t, target) != 0o644 {
				t.Fatal("fixture needs an initial 0644 file")
			}
			if err := os.Rename(filepath.Join(s.src, "foo"), filepath.Join(s.src, attr+"foo")); err != nil {
				t.Fatal(err)
			}
			save(t, s.home, "foo", "home edit\n")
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
	for _, tc := range []struct{ path, condition string }{
		{"subdir/test", "stat (joinPath .chezmoi.homeDir \"subdir\")"},
		{"example", "ne .chezmoi.command \"cat\""},
	} {
		t.Run("F02 scanned rendering "+tc.path, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, tc.path+".tmpl", "{{ if "+tc.condition+" }}"+marker+"{{ else }}safe{{ end }}")
			if s.tool(t, "chezmoi", "cat", "--", filepath.Join(s.home, tc.path)) != "safe" {
				t.Fatal("precondition: cat must render safe")
			}
			watched := s.probe(t, "observe")
			r := watched.json(t, "sync", "--apply")
			if strings.Contains(watched.calls(t), "unscanned content") {
				t.Error("apply wrote the blocked marker before verification")
			}
			if data, err := os.ReadFile(filepath.Join(s.home, tc.path)); err == nil {
				if string(data) != "safe" {
					t.Error("unscanned output reached the destination")
				}
			} else if !os.IsNotExist(err) || r.Error == "" {
				t.Fatalf("missing output without a rejection: %v", err)
			}
		})
	}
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
				result := caller.json(t, "sync", "--apply")
				checkFile(t, a.src, "file", "before\n")
				checkFile(t, a.home, "file", "edited\n")
				if result.Error == "" || len(result.Applied) != 0 {
					t.Error("sync accepted a stale source")
				}
			} else if caller.json(t, "update").Error == "" && a.git(t, "rev-parse", "HEAD") != a.git(t, "rev-parse", "shared") {
				t.Error("update reported success while the source stayed behind")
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
		if r.Error == "" {
			checkFile(t, s.src, "z", "edited\n")
		}
	})
	t.Run("F05 unrelated template", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "chosen", "pending")
		save(t, s.src, "broken.tmpl", "{{ .missing }}")
		s.json(t, "status", "chosen").expect(t, false, "")
		s.json(t, "sync", "--dry-run", "chosen").expect(t, true, "")
	})
	t.Run("F05 no external downloads", func(t *testing.T) {
		s := newSandbox(t, bin)
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			fmt.Fprint(w, "sample")
		}))
		defer server.Close()
		save(t, s.src, "chosen", "pending")
		save(t, s.src, ".chezmoiexternal.toml", fmt.Sprintf("[other]\ntype='file'\nurl='%s/sample'\n", server.URL))
		s.json(t, "status", "chosen").expect(t, false, "")
		if requests.Load() != 0 {
			t.Error("downloaded an unselected external file")
		}
	})
	for _, cmd := range []string{"status", "sync", "update"} {
		t.Run("F05 "+cmd+" does not run modify", func(t *testing.T) {
			requireUnix(t)
			s := newSandbox(t, bin)
			save(t, s.src, "chosen", "pending")
			if cmd == "update" {
				s.initGit(t)
				s.git(t, "branch", "--track", "local", "shared")
			}
			save(t, s.src, "modify_other", "#!/bin/sh\necho ran >> \"$HOME/observed\"\ncat\n")
			args := []string{cmd, "chosen"}
			if cmd == "update" {
				s.git(t, "add", ".")
				s.git(t, "commit", "-m", "add modifier")
				s.git(t, "switch", "local")
				args = []string{cmd}
			}
			r := s.json(t, args...)
			if _, err := os.Stat(filepath.Join(s.home, "observed")); !os.IsNotExist(err) {
				t.Error("modifier executed during " + cmd)
			}
			if cmd == "update" && s.git(t, "rev-parse", "HEAD") != s.git(t, "rev-parse", "shared") {
				t.Fatal("update did not pull the modifier")
			}
			r.expect(t, cmd == "sync", "")
		})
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
	t.Run("F06 deleted parent conflict", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "a", "sub/old")
		if err := os.Rename(filepath.Join(s.home, "sub"), filepath.Join(s.root, "removed")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(s.src, "sub", "old"), filepath.Join(s.src, "sub", "new")); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, "a", "after\n")
		for _, flag := range []string{"--dry-run", "--apply"} {
			r := s.json(t, "sync", flag)
			if r.Error == "" || *r.Checked || len(r.Applied) != 0 {
				t.Errorf("%s missed the parent conflict during preflight", flag)
			}
			checkFile(t, s.home, "a", "before\n")
		}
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
			s.env = append(s.env, "TEST_SYNC_EDIT_TARGET="+target)
			r := s.json(t, "sync", "--apply")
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
