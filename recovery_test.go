package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Kill only our disposable CLI, leaving its paused state writer alive.
// The inherited lock must exclude the next writer until the child exits.
func TestInterruptedWriter(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	if supportsReplacement {
		s.baseline(t, "a", "b")
	} else {
		s.baseline(t, "b")
	}
	save(t, s.src, "a", "new\n")
	save(t, s.src, "b", "later\n")
	probe := s.probe(t, "pause-state")
	cmd := exec.Command(probe.bin, "sync", "--apply")
	cmd.Dir, cmd.Env = probe.home, probe.env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		save(t, s.root, "calls.release", "")
	}()
	if !waitForFile(filepath.Join(s.root, "calls.ready")) {
		t.Fatal("writer never reached state set")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if cmd.Wait() == nil {
		t.Fatal("expected CLI termination")
	}
	checkFile(t, s.home, "a", "new\n")
	s.mustStatus(t).plan(t, "review a", "apply b")
	s.json(t, "sync", "--apply", "b").expect(t, false, "cannot lock sync state")
	locked := s.json(t, "recover", "--apply", "a")
	locked.expect(t, false, "cannot lock sync state")
	checkFile(t, s.home, "b", "before\n")
	save(t, s.root, "calls.release", "")
	if !waitForFile(filepath.Join(s.root, "calls.complete")) {
		t.Fatal("recording child did not finish")
	}
	s.json(t, "recover", "a").expect(t, true, "")
	// The probe writes calls.complete before exiting and releasing its inherited lock.
	deadline := time.Now().Add(5 * time.Second)
	r := s.json(t, "recover", "--apply", "a")
	for r.Error == locked.Error && time.Now().Before(deadline) {
		r.expect(t, false, locked.Error)
		time.Sleep(50 * time.Millisecond)
		r = s.json(t, "recover", "--apply", "a")
	}
	r.expect(t, true, "")
	s.mustStatus(t).plan(t, "apply b")
}

func TestRecovery(t *testing.T) {
	bin := buildCLI(t)
	for _, kind := range []string{"directory", "hidden mapping", "status only"} {
		t.Run("removal with "+kind, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "app", "initial\n")
			s.probe(t, "fail-state").json(t, "sync", "--apply", "app").expect(t, true, "chezmoi state")
			for _, dir := range []string{s.home, s.src} {
				if err := os.Remove(filepath.Join(dir, "app")); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "directory" {
				save(t, s.src, "private_app/config", "replacement\n")
			} else if kind == "status only" {
				save(t, s.src, "private_app", "replacement\n")
				save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if ne .chezmoi.command \"status\" }}app{{ end }}\n")
			} else {
				save(t, s.src, "private_app", "replacement\n")
				save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if eq .chezmoi.command \"managed\" }}app{{ end }}\n")
			}
			s.tool(t, "chezmoi", "status", "--recursive=false", "--", filepath.Join(s.home, "app"))
			s.json(t, "recover", "app").expect(t, false, "review")
			s.json(t, "recover", "--apply", "app").expect(t, false, "review")
			s.json(t, "sync", "--apply").expect(t, false, "recover")
			wantMissing(t, s.home, "app")
		})
	}
	for _, path := range []string{"app", "app/config"} {
		t.Run("overlapping selection "+path, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, path, "initial\n")
			s.probe(t, "fail-state").json(t, "sync", "--apply", path).expect(t, true, "chezmoi state")
			if err := os.Remove(filepath.Join(s.home, "app")); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(s.src, path)); err != nil {
				t.Fatal(err)
			}
			next := "app/config"
			if path != "app" {
				next = "app"
				if err := os.Remove(filepath.Join(s.src, "app")); err != nil {
					t.Fatal(err)
				}
			}
			save(t, s.src, "private_"+next, "replacement\n")
			save(t, s.src, "appendix", "ordinary\n")
			result := s.json(t, "sync", "--apply", next)
			result.expect(t, false, "recover")
			if len(result.Recovery) != 1 || result.Recovery[0].Path != path {
				t.Fatalf("missing overlapping record: %+v", result)
			}
			s.json(t, "sync", "--dry-run", next).expect(t, false, "recover")
			s.json(t, "sync", "--apply", "appendix").expect(t, false, "recover")
			wantMissing(t, s.home, "appendix")
			wantMissing(t, s.home, "app")
		})
	}
	for _, tc := range []struct{ name, contents string }{
		{"UTF8", "theme=manual\n"},
		{"UTF16", "t\x00h\x00e\x00m\x00e\x00=\x00x\x00\n\x00"},
		{"BOM", "\xff\xfet\x00h\x00e\x00m\x00e\x00=\x00x\x00\n\x00"},
	} {
		t.Run("manual encoding "+tc.name, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "config.ini", "original\n")
			s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
			save(t, s.src, "config.ini", tc.contents)
			save(t, s.home, "config.ini", tc.contents)
			// A new unrecorded result must never be accepted as a repair.
			s.json(t, "recover", "--apply", "config.ini").expect(t, false, "review")
			s.tool(t, "chezmoi", "apply", "--force")
			probe := s.probe(t, "fail-state")
			probe.json(t, "recover", "config.ini").expect(t, true, "")
			probe.json(t, "recover", "--apply", "config.ini").expect(t, true, "")
			checkFile(t, s.src, "config.ini", tc.contents)
			checkFile(t, s.home, "config.ini", tc.contents)
			s.mustStatus(t).plan(t)
		})
	}
	t.Run("parent baseline failure", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "new/private_item", "checked\n")
		result := s.probe(t, "fail-state").json(t, "sync", "--apply")
		result.expect(t, true, "chezmoi state")
		wantMissing(t, s.home, "new/item")
		if !slices.Equal(result.Failed, []string{"new/item"}) || len(result.Recovery) != 1 ||
			!slices.Equal(result.Recovery[0].Parents, []string{"new"}) {
			t.Fatalf("missing parent recovery record: %+v", result)
		}
		s.json(t, "sync", "--apply", "new/item").expect(t, false, "recover")
		s.mustStatus(t).plan(t, "review new/item")
		s.json(t, "recover", "--apply", "new/item").expect(t, false, "review")
		save(t, s.src, "new/other", "sibling\n")
		save(t, s.src, "unrelated", "separate\n")
		s.json(t, "sync", "--apply", "unrelated").expect(t, false, "recover")
		wantMissing(t, s.home, "unrelated")
		s.json(t, "sync", "--apply", "new/other").expect(t, false, "recover")
		wantMissing(t, s.home, "new/other")
		save(t, s.home, "new/item", "checked\n")
		s.json(t, "recover", "--apply", "new/item").expect(t, false, "parent")
		// Manually reconcile the planned file and its parent with chezmoi.
		s.tool(t, "chezmoi", "apply", "--parent-dirs", "--", filepath.Join(s.home, "new", "item"))
		s.json(t, "recover", "--apply", "new/item").expect(t, true, "")
		s.json(t, "sync", "--apply", "new/other").expect(t, true, "", "new/other")
		if err := os.Rename(filepath.Join(s.home, "new"), filepath.Join(s.root, "removed")); err != nil {
			t.Fatal(err)
		}
		save(t, s.src, "new/added", "later\n")
		s.json(t, "sync", "--apply", "new/added").expect(t, false, "chezmoi apply")
		wantMissing(t, s.home, "new")
	})
	t.Run("journal becomes read only", func(t *testing.T) {
		requireReplacement(t)
		requireUnix(t)
		if os.Geteuid() == 0 {
			t.Skip("requires ordinary directory permissions")
		}
		s := newSandbox(t, bin)
		s.baseline(t, "a", "b")
		old := s.tool(t, "chezmoi", "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(filepath.Join(s.home, "a")))
		save(t, s.src, "a", "after\n")
		save(t, s.src, "b", "later\n")
		journal := filepath.Join(s.home, ".chezmoi-sync")
		t.Cleanup(func() { os.Chmod(journal, 0o700) })
		probe := s.probe(t, "reset-batch")
		probe.env = append(probe.env, "TEST_SYNC_OLD_STATE="+old, "TEST_SYNC_READONLY_JOURNAL="+journal)
		r := probe.json(t, "sync", "--apply")
		if err := os.Chmod(journal, 0o700); err != nil {
			t.Fatal(err)
		}
		r.expect(t, true, "baseline", "b")
		if !slices.Equal(r.Unverified, []string{"a"}) {
			t.Fatalf("expected unverified a: %+v", r)
		}
		if len(r.Recovery) != 2 || r.Recovery[0].Path != "a" || r.Recovery[1].Path != "b" {
			t.Fatalf("expected both records after failed cleanup: %+v", r.Recovery)
		}
		// Clearing the completed file must leave the other path protected.
		s.json(t, "recover", "--apply", "b").expect(t, true, "")
		status := s.mustStatus(t, "a")
		if len(status.Recovery) != 1 || status.Recovery[0].Path != "a" {
			t.Fatalf("lost the recovery record for a: %+v", status)
		}
		s.json(t, "recover", "a").expect(t, true, "")
		save(t, s.home, "a", "before\n")
		s.json(t, "sync", "--apply").expect(t, false, "recover")
		s.json(t, "sync", "--apply", "a").expect(t, false, "recover")
		checkFile(t, s.home, "a", "before\n")
	})
	t.Run("missing effective source", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, ".chezmoiroot", "src\n")
		save(t, s.src, "src/a", "new\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		for _, path := range []string{filepath.Join(s.home, "a"), filepath.Join(s.src, "src", "a"), filepath.Join(s.src, "src")} {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
		status := s.mustStatus(t)
		if len(status.Recovery) != 1 || status.Recovery[0].Path != "a" {
			t.Fatalf("missing recovery: %+v", status)
		}
		status.plan(t, "review a")
		s.json(t, "recover", "a").expect(t, true, "")
		s.json(t, "recover", "--apply", "a").expect(t, true, "")
		s.mustStatus(t).plan(t)
		wantMissing(t, s.src, "src")
	})
	t.Run("masked capture", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		save(t, s.home, ".config/chezmoi/chezmoi.toml", "umask = 18\n")
		s.baseline(t, "example")
		save(t, s.home, "example", "private edit\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply", "example").expect(t, true, "chezmoi state")
		s.json(t, "recover", "example").expect(t, true, "")
		s.json(t, "recover", "--apply", "example").expect(t, true, "")
		checkFile(t, s.src, "example", "private edit\n")
		s.mustStatus(t, "example").plan(t)
	})
	t.Run("ignored directory", func(t *testing.T) {
		s := newSandbox(t, bin)
		if supportsReplacement {
			s.baseline(t, "a")
		}
		save(t, s.src, "a", "edited\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\nignored/\n")
		save(t, s.src, "ignored/.chezmoiexternal.toml", "invalid toml")
		s.json(t, "recover", "a").expect(t, true, "")
		s.json(t, "recover", "--apply", "a").expect(t, true, "")
		s.mustStatus(t, "a").plan(t)
	})
	t.Run("ignored external backup", func(t *testing.T) {
		s := newSandbox(t, bin)
		if supportsReplacement {
			s.baseline(t, "a")
		}
		save(t, s.src, "a", "edited\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		save(t, s.src, ".chezmoiexternal.toml.bak", "invalid toml")
		result := s.json(t, "recover", "--apply", "a")
		result.expect(t, true, "")
		if !slices.Equal(result.Recovered, []string{"a"}) {
			t.Fatal("backup prevented recovery")
		}
		s.mustStatus(t, "a").plan(t)
	})
	t.Run("earlier baseline invalidated", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		s.baseline(t, "a", "b")
		old := s.tool(t, "chezmoi", "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(filepath.Join(s.home, "a")))
		save(t, s.src, "a", "after\n")
		save(t, s.src, "b", "later\n")
		probe := s.probe(t, "reset-batch")
		probe.env = append(probe.env, "TEST_SYNC_OLD_STATE="+old)
		r := probe.json(t, "sync", "--apply")
		r.expect(t, true, "baseline", "b")
		if !slices.Equal(r.Unverified, []string{"a"}) || len(r.Recovery) != 1 || r.Recovery[0].Path != "a" {
			t.Fatalf("missing recovery for an invalidated earlier write: %+v", r)
		}
		s.mustStatus(t).plan(t, "review a")
		save(t, s.home, "a", "before\n")
		s.json(t, "sync", "--apply").expect(t, false, "recover")
		checkFile(t, s.home, "a", "before\n")
		checkFile(t, s.home, "b", "later\n")
	})
	t.Run("manually completed removal", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		s.baseline(t, "example")
		save(t, s.src, "example", "second\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		home, source := filepath.Join(s.home, "example"), filepath.Join(s.src, "example")
		if err := os.Remove(source); err != nil {
			t.Fatal(err)
		}
		s.json(t, "recover", "--apply", "example").expect(t, false, "review")
		checkFile(t, s.home, "example", "second\n")
		if err := os.Remove(home); err != nil {
			t.Fatal(err)
		}
		// Both names gone but a baseline still exists.
		s.json(t, "recover", "--apply", "example").expect(t, false, "review")
		save(t, s.src, "example", "second\n")
		save(t, s.home, "example", "second\n")
		s.tool(t, "chezmoi", "destroy", "--force", "--", home)
		s.json(t, "recover", "example").expect(t, true, "")
		s.mustStatus(t).plan(t, "review example")
		s.json(t, "recover", "--apply", "example").expect(t, true, "")
		s.mustStatus(t).plan(t)
		wantMissing(t, s.home, "example")
		wantMissing(t, s.src, "example")
	})
	t.Run("changed source mode during recovery", func(t *testing.T) {
		requireReplacement(t)
		requireUnix(t)
		s := newSandbox(t, bin)
		s.baseline(t, "private_example")
		save(t, s.home, "example", "edited\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		s.json(t, "recover", "example").expect(t, true, "")
		probe := s.probe(t, "chmod-source")
		probe.env = append(probe.env, "TEST_SYNC_SOURCE="+filepath.Join(s.src, "private_example"))
		result := probe.json(t, "recover", "--apply", "example")
		if !strings.Contains(probe.calls(t), "source mode changed") {
			t.Fatal("test did not change the source mode")
		}
		if result.Error == "" || len(result.Recovered) != 0 || len(result.Recovery) != 1 {
			t.Fatalf("accepted a change during recovery: %+v", result)
		}
		s.mustStatus(t).plan(t, "review example")
		// Manually reconcile a different result before a new recovery.
		save(t, s.src, "private_example", "resolved\n")
		s.tool(t, "chezmoi", "apply")
		s.json(t, "recover", "--apply", "example").expect(t, true, "")
		checkFile(t, s.home, "example", "resolved\n")
		s.mustStatus(t).plan(t)
	})
	t.Run("changed baseline during recovery", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		s.baseline(t, "example")
		old := s.tool(t, "chezmoi", "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(filepath.Join(s.home, "example")))
		save(t, s.src, "example", "replacement\n")
		s.probe(t, "fail-state").json(t, "sync", "--apply").expect(t, true, "chezmoi state")
		probe := s.probe(t, "reset-state")
		probe.env = append(probe.env, "TEST_SYNC_OLD_STATE="+old)
		r := probe.json(t, "recover", "--apply", "example")
		if !strings.Contains(probe.calls(t), "baseline reset") {
			t.Fatal("test did not change the baseline")
		}
		if r.Error == "" || len(r.Recovered) != 0 {
			t.Fatalf("ignored a late baseline change: %+v", r)
		}
		s.mustStatus(t).plan(t, "review example")
	})
	for _, direction := range []string{"apply", "re-add"} {
		for _, edit := range []string{"home", "source"} {
			t.Run("reverted "+direction+" "+edit, func(t *testing.T) {
				requireReplacement(t)
				s := newSandbox(t, bin)
				s.baseline(t, "example", "other")
				from := s.src
				if direction == "re-add" {
					from = s.home
				}
				save(t, from, "example", "second\n")
				failed := s.probe(t, "fail-state").json(t, "sync", "--apply")
				failed.expect(t, true, "chezmoi state")
				if !slices.Equal(failed.Unverified, []string{"example"}) {
					t.Fatalf("missing unverified write: %+v", failed)
				}
				for _, dir := range []string{s.home, s.src} {
					checkFile(t, dir, "example", "second\n")
				}
				status := s.mustStatus(t)
				status.plan(t, "review example")
				if len(status.Recovery) != 1 || status.Recovery[0].Path != "example" || status.Recovery[0].Action != direction {
					t.Fatalf("missing recovery information: %+v", status)
				}
				home, source := "second\n", "second\n"
				if edit == "home" {
					home = "before\n"
					save(t, s.home, "example", home)
				} else {
					source = "before\n"
					save(t, s.src, "example", source)
				}
				s.json(t, "sync", "--apply").expect(t, false, "recover")
				s.json(t, "sync", "--apply", "example").expect(t, false, "recover")
				s.json(t, "recover", "--apply", "example").expect(t, false, "review")
				checkFile(t, s.home, "example", home)
				checkFile(t, s.src, "example", source)
				// A full snapshot cannot be taken while any write is unresolved.
				save(t, s.src, "other", "unrelated\n")
				s.json(t, "sync", "--apply", "other").expect(t, false, "recover")
				checkFile(t, s.home, "other", "before\n")
				checkFile(t, s.home, "example", home)
				checkFile(t, s.src, "example", source)
				s.mustStatus(t).plan(t, "review example", "apply other")
			})
		}
	}
	for _, mode := range []string{"fail-state", "lost-reply"} {
		t.Run(mode, func(t *testing.T) {
			requireReplacement(t)
			s := newSandbox(t, bin)
			s.baseline(t, "a", "b")
			save(t, s.src, "a", "second\n")
			save(t, s.src, "b", "later\n")
			failed := s.probe(t, mode).json(t, "sync", "--apply")
			failed.expect(t, true, "chezmoi state")
			if !slices.Equal(failed.Skipped, []string{"b"}) || len(failed.Recovery) != 1 || !slices.Equal(failed.Recovery[0].Later, []string{"b"}) {
				t.Fatalf("missing interrupted batch: %+v", failed)
			}
			probe := s.probe(t, "record")
			initial := strings.Count(probe.calls(t), "state set\n")
			probe.json(t, "recover", "a").expect(t, true, "")
			if strings.Count(probe.calls(t), "state set\n") != initial {
				t.Fatal("recovery preview wrote state")
			}
			s.mustStatus(t).plan(t, "review a", "apply b")
			recovered := probe.json(t, "recover", "--apply", "a")
			recovered.expect(t, true, "")
			if !slices.Equal(recovered.Recovered, []string{"a"}) {
				t.Fatalf("missing receipt: %+v", recovered)
			}
			if got := strings.Count(probe.calls(t), "state set\n") - initial; got != map[string]int{"fail-state": 1, "lost-reply": 0}[mode] {
				t.Fatalf("unexpected number of baseline writes: %d", got)
			}
			save(t, s.home, "a", "before\n")
			s.mustStatus(t).plan(t, "re-add a", "apply b")
			s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
			checkFile(t, s.src, "a", "before\n")
			checkFile(t, s.home, "b", "before\n")
		})
	}
	t.Run("dependent template outside initial plan", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		save(t, s.src, "a", "before\n")
		save(t, s.src, "z.tmpl", `include: {{ include "a" }}`)
		s.tool(t, "chezmoi", "apply")
		save(t, s.home, "a", "after\n")
		r := s.json(t, "sync", "--apply")
		r.expect(t, true, "remaining", "a")
		if !slices.Equal(r.Remaining, []string{"z"}) {
			t.Fatalf("missing follow-up: %+v", r)
		}
		checkFile(t, s.home, "z", "include: before\n")
		s.mustStatus(t).plan(t, "apply z")
	})
	t.Run("candidate changed after earlier write", func(t *testing.T) {
		requireReplacement(t)
		s := newSandbox(t, bin)
		save(t, s.src, "z.tmpl", `include: {{ include "a" }}`)
		s.baseline(t, "a", "b.tmpl", "c")
		save(t, s.home, "a", "after\n")
		save(t, s.src, "b.tmpl", `include: {{ include "a" }}`)
		save(t, s.src, "c", "later\n")
		r := s.json(t, "sync", "--apply")
		r.expect(t, true, "changed since planning", "a")
		if !slices.Equal(r.Failed, []string{"b"}) || !slices.Equal(r.Skipped, []string{"c"}) || len(r.Unverified) != 0 || len(r.Recovery) != 0 {
			t.Fatalf("wrong partial result: %+v", r)
		}
		checkFile(t, s.home, "b", "before\n")
		checkFile(t, s.home, "c", "before\n")
		if !slices.Equal(r.Remaining, []string{"z"}) {
			t.Fatalf("partial write missed a new template change: %+v", r)
		}
		checkFile(t, s.home, "z", "include: before\n")
	})
	t.Run("read only commands leave no journal", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "example")
		save(t, s.home, "example", "after\n")
		s.mustStatus(t).plan(t, "re-add example")
		s.json(t, "sync").expect(t, true, "")
		if _, err := os.Lstat(filepath.Join(s.home, ".chezmoi-sync")); !os.IsNotExist(err) {
			t.Fatal("preview created state")
		}
	})
}

// A new interrupted write has two verified exits. The user may reconcile
// the checked result with recover or rewind the entire interrupted batch.
func TestRewindInterruptedSync(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	// On platforms without replacement support both writes must be creates.
	if supportsReplacement {
		s.baseline(t, "a", "b")
	}
	save(t, s.src, "a", "after\n")
	save(t, s.src, "b", "later\n")
	r := s.probe(t, "fail-state").json(t, "sync", "--apply", "a")
	r.expect(t, true, "chezmoi state")
	ids := snapshotIDs(t, s)
	if len(ids) != 1 || len(r.Recovery) != 1 {
		t.Fatal("missing interruption evidence")
	}
	id := ids[0]
	s.json(t, "sync", "--apply", "b").expect(t, false, "recover")
	s.json(t, "restore", "1").expect(t, false, "recover")
	s.json(t, "restore", id).expect(t, true, "")
	checkFile(t, s.home, "a", "after\n")
	s.json(t, "restore", "--apply", id).expect(t, true, "")
	checkFile(t, s.src, "a", "after\n")
	if supportsReplacement {
		checkFile(t, s.home, "a", "before\n")
		checkFile(t, s.home, "b", "before\n")
	} else {
		wantMissing(t, s.home, "a")
		wantMissing(t, s.home, "b")
	}
	status := s.mustStatus(t)
	status.plan(t, "apply a", "apply b")
	if len(snapshotIDs(t, s)) != 0 || len(status.Recovery) != 0 {
		t.Fatal("resolved interruption still pending")
	}
	s.json(t, "sync", "--apply", "b").expect(t, true, "", "b")
}

func TestRecoverPreservesLaterEdits(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "b")
	save(t, s.src, "a", "after\n")
	s.probe(t, "fail-state").json(t, "sync", "--apply", "a").expect(t, true, "chezmoi state")
	save(t, s.home, "b", "edited while interrupted\n")
	s.json(t, "recover", "--apply", "a").expect(t, true, "")
	s.json(t, "restore", "1").expect(t, true, "")
	s.json(t, "restore", "--apply", "1").expect(t, true, "later edits")
	checkFile(t, s.home, "b", "edited while interrupted\n")
	checkFile(t, s.home, "a", "after\n")
}
