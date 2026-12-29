package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCLIPolicy(t *testing.T) {
	bin := buildCLI(t)
	t.Run("preview outside home", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		const path = "my config"
		abs := filepath.Join(s.home, path)
		save(t, s.src, path, "pending\n")
		save(t, s.src, "other", "unselected\n")
		// sandbox.run uses home as the working directory. Keep HOME and
		// USERPROFILE in the subprocess environment pointed at the destination.
		outside := s
		outside.home = s.root
		// Flag conflicts fail before path selection. Check that each -n position
		// keeps the absolute path selected and leaves "other" out of the plan.
		for _, args := range [][]string{
			{"sync", "-n", abs},
			{"sync", abs, "-n"},
			{"-n", "sync", abs},
			{"sync", path, "--dry-run", "--verbose", "--path-style=absolute"},
		} {
			r := outside.trailingJSON(t, args...)
			r.expect(t, true, "")
			r.plan(t, "apply "+path)
			if got := r.Changes[0].Status; got != " A" {
				t.Fatalf("%v: new file status = %q, want %q", args, got, " A")
			}
			wantMissing(t, s.home, path)
		}
		outside.trailingJSON(t, "-n", "sync", path, "--apply").expect(t, false, "invalid command or flags")
		for _, flags := range [][]string{{"-apply"}, {"-dry-run", "--apply"}, {"-verbose", "--apply"}} {
			out := outside.cli(t, append([]string{"sync", path, "--json"}, flags...)...)
			if out.code != 2 || out.stdout != "" || out.stderr == "" {
				t.Fatalf("unsafe options %v: %+v", flags, out)
			}
		}
		wantMissing(t, s.home, path)
		wantMissing(t, s.home, "other")
		wantMissing(t, s.home, ".chezmoi-sync")
	})

	t.Run("configured destination", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		dest := filepath.Join(s.root, "custom home")
		if err := os.Mkdir(dest, 0o700); err != nil {
			t.Fatal(err)
		}
		save(t, s.home, ".config/chezmoi/chezmoi.toml", fmt.Sprintf("destDir = %q\n", filepath.ToSlash(dest)))
		save(t, s.src, "dot_sample file", "incoming\n")
		const path = ".sample file"
		absolute := filepath.Join(dest, path)
		if out := s.cli(t, "-p", "absolute", "status", path); out != (output{stdout: " A " + absolute + "  apply\n"}) {
			t.Fatalf("absolute path: %+v", out)
		}
		if out := s.cli(t, "status", absolute, "--path-style", "relative"); out != (output{stdout: " A " + path + "  apply\n"}) {
			t.Fatalf("relative path: %+v", out)
		}
		orig := s.cli(t, "status", "--json", path)
		if styled := s.cli(t, "--json", "-v", "-p", "absolute", "status", absolute); orig.code != 0 || orig != styled || strings.Contains(styled.stdout, "custom home") {
			t.Fatalf("changed JSON: %+v vs %+v", orig, styled)
		}
	})

	t.Run("clean and review output", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "seed", "new\n")
		s.initGit(t)
		s.json(t, "sync", "--apply", "seed").expect(t, true, "", "seed")
		if out := s.cli(t); out != (output{}) {
			t.Fatalf("expected silent clean status: %+v", out)
		}
		s.baseline(t, "one", "two", "incoming", "local")
		for _, name := range []string{"one", "two"} {
			save(t, s.src, name, "source\n")
			save(t, s.home, name, "home\n")
		}
		save(t, s.src, "incoming", "edited\n")
		save(t, s.home, "local", "edited\n")
		out := s.cli(t, "status")
		if out.code != 0 || out.stderr != "" || strings.Count(out.stdout, "chezmoi-sync status -v") != 1 ||
			strings.Contains(out.stdout, "Compare") || strings.Contains(out.stdout, "git:") || strings.Contains(out.stdout, "snapshot ") {
			t.Fatalf("unexpected compact status: %+v", out)
		}
		for _, row := range []string{
			` M incoming +apply`,
			`MM local +re-add`,
			`MM one +review +\(both changed\)`,
			`MM two +review +\(both changed\)`,
		} {
			if !regexp.MustCompile("(?m)^" + row + "$").MatchString(out.stdout) {
				t.Errorf("missing row %q in %q", row, out.stdout)
			}
		}
		verbose := s.cli(t, "status", "-v", "-p", "absolute")
		if verbose.code != 0 || verbose.stderr != "" {
			t.Fatalf("verbose status failed: %+v", verbose)
		}
		for _, detail := range []string{"Compare", "git:", "snapshot 1 ", "source changed", filepath.Join(s.home, "incoming")} {
			if !strings.Contains(verbose.stdout, detail) {
				t.Errorf("missing %q in %q", detail, verbose.stdout)
			}
		}
		selected := s.cli(t, "status", "one")
		if selected.code != 0 || selected.stderr != "" || !strings.Contains(selected.stdout, "Compare") || strings.Contains(selected.stdout, "MM two") {
			t.Fatalf("unexpected selected guidance: %+v", selected)
		}
		blocked := s.cli(t, "sync", "--apply")
		if blocked.code != 1 || !strings.Contains(blocked.stdout, "Compare") || !strings.Contains(blocked.stderr, "review required") {
			t.Fatalf("unexpected blocked sync: %+v", blocked)
		}
		r := s.trailingJSON(t, "sync", "--apply", "one", "-v", "-p", "absolute")
		r.expect(t, false, "review required")
		r.plan(t, "review one")
		if strings.Contains(r.Error, "Compare") || r.Git == nil || len(r.Snapshots) != 1 {
			t.Fatalf("unexpected JSON report: %+v", r)
		}
		checkFile(t, s.home, "incoming", "before\n")
		checkFile(t, s.src, "local", "before\n")
		checkFile(t, s.home, "one", "home\n")
		checkFile(t, s.src, "one", "source\n")
	})
}
