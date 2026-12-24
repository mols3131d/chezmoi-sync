package main

import (
	"os"
	"path/filepath"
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
		for _, args := range [][]string{{"sync"}, {"sync", "--dry-run"}, {"status"}} {
			r := s.json(t, args...)
			r.expect(t, args[0] == "sync", "")
			r.plan(t, want...)
			checkFile(t, s.home, "pending", "before\n")
			checkFile(t, s.src, "pending", "after\n")
			checkFile(t, s.src, "dot_local file", "before\n")
			checkFile(t, s.home, ".local file", "edited\n")
		}
		defaultView, explicit := s.cli(t), s.cli(t, "status")
		if defaultView != explicit || defaultView.code != 0 || defaultView.stderr != "" ||
			!strings.Contains(defaultView.stdout, "pending") || !strings.Contains(defaultView.stdout, ".local file") {
			t.Fatal("expected the default command to show both pending paths")
		}

		applied := s.json(t, "sync", "--apply")
		applied.expect(t, true, "", "pending", ".local file")
		applied.plan(t, want...)
		checkFile(t, s.home, "pending", "after\n")
		checkFile(t, s.src, "dot_local file", "edited\n")
		clean := s.json(t, "status")
		clean.expect(t, false, "")
		clean.plan(t)
	})
	t.Run("explicit selection", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "clean", "pending")
		save(t, s.src, "pending", "after\n")
		save(t, s.home, "unmanaged", "unmanaged\n")
		for _, name := range []string{"pending", "~/pending", filepath.Join(s.home, "pending")} {
			r := s.json(t, "status", name)
			r.expect(t, false, "")
			r.plan(t, "apply pending")
		}
		for _, bad := range []string{"clean", "unmanaged", "missing", "../outside", ".", "", filepath.Join(s.root, "outside")} {
			commands := [][]string{{"sync"}, {"sync", "--dry-run"}, {"sync", "--apply"}}
			// Unchanged managed files are valid status inputs (C5, open contract).
			if bad != "clean" {
				commands = append(commands, []string{"status"})
			}
			for _, paths := range [][]string{{bad}, {"pending", bad}, {bad, "pending"}} {
				for _, args := range commands {
					r := s.json(t, append(args, paths...)...)
					pathError := strings.Contains(r.Error, "expected a home file") || strings.Contains(r.Error, "no pending file change")
					if *r.Checked || len(r.Applied) > 0 || !pathError {
						t.Fatalf("%v %q: expected rejection of the entire selection, got %q", args, paths, r.Error)
					}
					checkFile(t, s.home, "pending", "before\n")
					checkFile(t, s.src, "pending", "after\n")
				}
			}
		}
		s.json(t, "sync", "--apply", "pending").expect(t, true, "", "pending")
		checkFile(t, s.home, "pending", "after\n")
		checkFile(t, s.home, "unmanaged", "unmanaged\n")
	})
	t.Run("scanner failures", func(t *testing.T) {
		for _, side := range []string{"source", "home", "broken config"} {
			t.Run(side, func(t *testing.T) {
				s := newSandbox(t, bin)
				s.baseline(t, "a", "b")
				save(t, s.src, "a", "safe\n")
				from, to := s.src, s.home
				if side == "home" {
					from, to = to, from
				}
				reason := "betterleaks finding"
				if side == "broken config" {
					save(t, s.src, ".betterleaks.local.toml", "[malformed")
					reason = "betterleaks failed"
				}
				save(t, from, "b", marker)
				for _, args := range [][]string{{"sync"}, {"sync", "--dry-run"}, {"sync", "--apply"}} {
					s.json(t, args...).expect(t, false, reason)
					checkFile(t, s.home, "a", "before\n")
					checkFile(t, to, "b", "before\n")
				}
				out := s.cli(t, "sync")
				if out.code != 1 || !strings.Contains(out.stderr, reason) || strings.Contains(out.stdout, "Checks passed") {
					t.Fatal("scanner failure not reported on stderr")
				}
			})
		}
	})
	t.Run("partial verification", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first")
		save(t, s.src, "b", "second")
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
		checkFile(t, s.home, "a", "first")
		checkFile(t, s.home, "b", "second")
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
		s.json(t, "sync", "--apply", "safe").expect(t, true, "", "safe")
		checkFile(t, s.home, "safe", "incoming\n")
		checkFile(t, s.home, "both", "edited\n")
		checkFile(t, s.src, "both", "incoming\n")
	})
}
