package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestE2E(t *testing.T) {
	bin := buildCLI(t)
	t.Run("status and preview", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "pending", "dot_local file")
		save(t, s.src, "pending", "after\n")
		save(t, s.home, ".local file", "edited\n")
		want := []string{"apply pending", "re-add .local file"}
		before := map[string]os.FileMode{}
		for _, path := range []string{
			filepath.Join(s.src, "pending"), filepath.Join(s.home, "pending"),
			filepath.Join(s.src, "dot_local file"), filepath.Join(s.home, ".local file"),
		} {
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			before[path] = info.Mode()
		}
		checkUnchanged := func() {
			t.Helper()
			for path, mode := range before {
				if info, err := os.Lstat(path); err != nil || info.Mode() != mode {
					t.Fatalf("preview changed file type or permissions of %q", path)
				}
			}
			checkFile(t, s.home, "pending", "before\n")
			checkFile(t, s.src, "pending", "after\n")
			checkFile(t, s.src, "dot_local file", "before\n")
			checkFile(t, s.home, ".local file", "edited\n")
		}
		for _, args := range [][]string{{"sync"}, {"sync", "--dry-run"}, {"status"}} {
			r := s.json(t, args...)
			r.expect(t, args[0] == "sync", "")
			r.plan(t, want...)
			for _, change := range r.Changes {
				if change.Status != map[string]string{"pending": " M", ".local file": "MM"}[change.Path] {
					t.Fatalf("incorrect status for %q: %q", change.Path, change.Status)
				}
			}
			checkUnchanged()
		}
		for _, args := range [][]string{{"sync"}, {"sync", "--dry-run"}} {
			out := s.cli(t, args...)
			if out.code != 0 || out.stderr != "" || !strings.Contains(out.stdout, "Checks passed") ||
				!strings.Contains(out.stdout, "--apply") || strings.Contains(out.stdout, "verified:") {
				t.Fatalf("%v did not report a successful preview", args)
			}
			checkUnchanged()
		}
		defaultView, explicit := s.cli(t), s.cli(t, "status")
		if defaultView != explicit || defaultView.code != 0 || defaultView.stderr != "" ||
			!strings.Contains(defaultView.stdout, "pending") || !strings.Contains(defaultView.stdout, ".local file") {
			t.Fatal("expected the default command to show both pending paths")
		}

		applied := s.json(t, "sync", "--apply")
		if !supportsReplacement {
			applied.expect(t, true, "unsupported operation")
			checkUnchanged()
			return
		}
		applied.expect(t, true, "", "pending", ".local file")
		applied.plan(t, want...)
		checkFile(t, s.home, "pending", "after\n")
		checkFile(t, s.src, "dot_local file", "edited\n")
		for _, args := range [][]string{{"status"}, {"sync"}, {"sync", "--dry-run"}, {"sync", "--apply"}} {
			clean := s.json(t, args...)
			clean.expect(t, false, "")
			clean.plan(t)
			checkFile(t, s.home, "pending", "after\n")
			checkFile(t, s.src, "dot_local file", "edited\n")
		}
	})
	t.Run("explicit selection", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "clean", "pending", "other")
		save(t, s.src, "pending", "after\n")
		save(t, s.src, "other", "not selected\n")
		save(t, s.home, "unmanaged", "unmanaged\n")
		for _, name := range []string{"pending", "~/pending", filepath.Join(s.home, "pending")} {
			r := s.json(t, "status", name)
			r.expect(t, false, "")
			r.plan(t, "apply pending")
		}
		for _, args := range [][]string{{"sync", "pending"}, {"sync", "--dry-run", "pending"}} {
			r := s.json(t, args...)
			r.expect(t, true, "")
			r.plan(t, "apply pending")
			checkFile(t, s.home, "pending", "before\n")
			checkFile(t, s.home, "other", "before\n")
		}
		reject := func(rejected string, args ...string) {
			t.Helper()
			s.json(t, args...).expect(t, false, strconv.Quote(rejected))
			checkFile(t, s.home, "pending", "before\n")
			checkFile(t, s.src, "pending", "after\n")
		}
		for _, bad := range []string{"clean", "unmanaged", "missing"} {
			commands := [][]string{{"sync"}, {"sync", "--dry-run"}, {"sync", "--apply"}}
			if bad != "clean" {
				commands = append(commands, []string{"status"})
			}
			for _, paths := range [][]string{{bad}, {"pending", bad}, {bad, "pending"}} {
				for _, args := range commands {
					reject(bad, append(args, paths...)...)
				}
			}
		}
		// Exercise empty and absolute arguments across the process boundary.
		for _, tc := range []struct{ path, rejected string }{
			{"", ""},
			{filepath.Join(s.root, "outside"), filepath.Join("..", "outside")},
		} {
			reject(tc.rejected, "status", tc.path)
			reject(tc.rejected, "sync", "--apply", tc.path)
			reject(tc.rejected, "sync", "--apply", "pending", tc.path)
			reject(tc.rejected, "sync", "--apply", tc.path, "pending")
		}
		if !supportsReplacement {
			s.json(t, "sync", "--apply", "pending").expect(t, true, "unsupported operation")
			checkFile(t, s.home, "pending", "before\n")
			return
		}
		s.json(t, "sync", "--apply", "pending").expect(t, true, "", "pending")
		checkFile(t, s.home, "pending", "after\n")
		checkFile(t, s.home, "other", "before\n")
		checkFile(t, s.home, "unmanaged", "unmanaged\n")
	})
	t.Run("scanner failures", func(t *testing.T) {
		for _, tc := range []struct {
			name         string
			home, broken bool
		}{
			{"source", false, false},
			{"home", true, false},
			{"broken config", false, true},
			{"home broken config", true, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s := newSandbox(t, bin)
				s.baseline(t, "a", "b")
				save(t, s.src, "a", "safe\n")
				from, to := s.src, s.home
				if tc.home {
					from, to = to, from
				}
				reason := "betterleaks finding"
				if tc.broken {
					save(t, s.src, ".betterleaks.local.toml", "[malformed")
					reason = "betterleaks failed"
				}
				save(t, from, "b", marker)
				checkUnchanged := func() {
					t.Helper()
					checkFile(t, s.home, "a", "before\n")
					checkFile(t, to, "b", "before\n")
					checkFile(t, from, "b", marker)
				}
				out := s.cli(t, "sync")
				if out.code != 1 || !strings.Contains(out.stderr, reason) || strings.Contains(out.stdout, "Checks passed") {
					t.Fatal("scanner failure not reported on stderr")
				}
				checkUnchanged()
				for _, args := range [][]string{{"sync", "--dry-run", "b"}, {"sync", "--apply"}, {"sync", "--apply", "b"}} {
					s.json(t, args...).expect(t, false, reason)
					checkUnchanged()
				}
			})
		}
	})
	for _, side := range []string{"source", "home"} {
		t.Run("partial verification "+side, func(t *testing.T) {
			s := newSandbox(t, bin)
			from, to := s.src, s.home
			if side == "home" {
				requireReplacement(t)
				s.baseline(t, "a", "b")
				from, to = s.home, s.src
			}
			save(t, from, "a", "first")
			save(t, from, "b", "second")
			s = s.probe(t, "fail-second")
			r := s.json(t, "sync", "--apply")
			failed, err := os.ReadFile(filepath.Join(s.root, "calls.failed"))
			if err != nil {
				t.Fatalf("second verify never reached: %v", err)
			}
			verified := map[string]string{"a": "b", "b": "a"}[string(failed)]
			if verified == "" || !strings.Contains(r.Error, `"`+string(failed)+`"`) {
				t.Fatal("wrong failing path")
			}
			r.expect(t, true, "chezmoi verify", verified)
			if len(r.Unverified) != 1 || r.Unverified[0] != string(failed) {
				t.Fatalf("unverified = %q, want %q", r.Unverified, failed)
			}
			checkFile(t, to, "a", "first")
			checkFile(t, to, "b", "second")
		})
	}
	t.Run("update missing effective source", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, ".chezmoiroot", "src\n")
		s.initGit(t)
		s.git(t, "branch", "--track", "local", "shared")
		save(t, s.src, "src/a", "incoming\n")
		s.git(t, "add", "src/a")
		s.git(t, "commit", "-m", "first managed file")
		s.git(t, "switch", "local")
		wantMissing(t, s.src, "src")
		updated := s.json(t, "update")
		updated.expect(t, false, "")
		updated.plan(t, "apply a")
		wantMissing(t, s.home, "a")
	})
	t.Run("update guards", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "example")
		watched := s.probe(t, "record")
		reject := func() {
			t.Helper()
			watched.json(t, "update").expect(t, false, "clean checkout")
			if strings.Contains(watched.calls(t), "update\n") {
				t.Fatal("update was invoked despite failed preconditions")
			}
		}
		reject() // Not a repository.
		s.initGit(t)
		reject() // Repository without upstream.
		s.git(t, "switch", "-c", "local", "--track", "shared")
		save(t, s.src, "example", "local\n")
		reject() // Dirty.
		s.git(t, "commit", "-am", "unpublished")
		reject() // Ahead.
		checkFile(t, s.home, "example", "before\n")
	})
	t.Run("pull review and selective apply", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "both", "safe")
		s.initGit(t)
		s.git(t, "branch", "--track", "local", "shared")
		save(t, s.src, "both", "incoming\n")
		save(t, s.src, "safe", "incoming\n")
		s.git(t, "commit", "-am", "incoming changes")
		s.git(t, "switch", "local")
		save(t, s.home, "both", "edited\n")
		s.json(t, "sync", "--apply").expect(t, false, "behind")
		updated := s.json(t, "update")
		updated.expect(t, false, "")
		updated.plan(t, "review both", "apply safe")
		if updated.Git == nil || updated.Git.Behind != 0 || updated.Git.Dirty {
			t.Fatal("stale Git report after update")
		}
		checkFile(t, s.home, "safe", "before\n")
		s.json(t, "sync", "--apply").expect(t, false, "review required")
		checkFile(t, s.home, "safe", "before\n")
		if supportsReplacement {
			s.json(t, "sync", "--apply", "safe").expect(t, true, "", "safe")
			checkFile(t, s.home, "safe", "incoming\n")
		} else {
			s.json(t, "sync", "--apply", "safe").expect(t, true, "unsupported operation")
			checkFile(t, s.home, "safe", "before\n")
		}
		checkFile(t, s.home, "both", "edited\n")
		checkFile(t, s.src, "both", "incoming\n")
	})
}
