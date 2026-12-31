package e2e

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
			if out.code != 0 || out.stderr != "" || !strings.Contains(out.stdout, "Preview only") ||
				!strings.Contains(out.stdout, "--apply") || strings.Contains(out.stdout, "applied:") {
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
		s.json(t, "sync", "--apply", "pending").expect(t, true, "", "pending")
		checkFile(t, s.home, "pending", "after\n")
		checkFile(t, s.home, "other", "before\n")
		checkFile(t, s.home, "unmanaged", "unmanaged\n")
	})
}
