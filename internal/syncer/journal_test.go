package syncer

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestJournalMetadata(t *testing.T) {
	home := t.TempDir()
	root := testRoot(t, home)
	j, err := openJournal(root, true)
	if err != nil {
		t.Fatal(err)
	}
	defer j.close()
	if other, err := openJournal(root, true); err == nil {
		other.close()
		t.Fatal("two writers acquired the same journal")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(home, stateDir))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatal("journal is not private")
		}
	}
	put(t, filepath.Join(home, stateDir, "run-broken.json"), "{")
	if err := j.load(nil, &Report{}); err == nil || !strings.Contains(err.Error(), "invalid recovery") {
		t.Fatalf("accepted a truncated record: %v", err)
	}
}

func TestJournalDoesNotFollowSymlink(t *testing.T) {
	home, other := t.TempDir(), t.TempDir()
	if err := os.Symlink(other, filepath.Join(home, stateDir)); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink permission: %v", err)
		}
		t.Fatal(err)
	}
	if j, err := openJournal(testRoot(t, home), true); err == nil {
		j.close()
		t.Fatal("followed a symlink for journal writes")
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) > 0 {
		t.Fatalf("unexpected outside files %v: %v", entries, err)
	}
}

func TestJournalOutsideCheckout(t *testing.T) {
	f := setup(t)
	state := filepath.Join(f.dest, stateDir)
	if err := os.Rename(f.src, state); err != nil {
		t.Fatal(err)
	}
	for i, flag := range f.flags {
		if flag == f.src {
			f.flags[i] = state
		}
	}
	put(t, filepath.Join(state, "example"), "proposal\n")
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected state directory overlap rejection: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(state, "lock")); !os.IsNotExist(err) {
		t.Fatal("wrote a lock inside source")
	}
	if _, err := os.Lstat(filepath.Join(f.dest, "example")); !os.IsNotExist(err) {
		t.Fatal("applied a file before checking journal location")
	}
}

func TestJournalOutsideEffectiveSource(t *testing.T) {
	f := setup(t)
	state := filepath.Join(f.dest, stateDir)
	put(t, filepath.Join(state, "example"), "proposal\n")
	put(t, filepath.Join(f.src, ".chezmoiroot"), "root\n")
	if err := os.Symlink(state, filepath.Join(f.src, "root")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink permission: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected effective source overlap rejection: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(state, "lock")); !os.IsNotExist(err) {
		t.Fatal("wrote a lock inside the resolved source")
	}
	put(t, filepath.Join(f.src, ".chezmoiroot"), "root/missing\n")
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap through existing parent of absent source: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(state, "lock")); !os.IsNotExist(err) {
		t.Fatal("created a lock before checking the missing source")
	}
}

// Recreate the on-disk evidence left after displacing the original or after
// installing the new file and then seeing a user deletion. Neither case
// justifies creating a name or deleting the retained copy on recovery.
func TestInterruptedReplacement(t *testing.T) {
	for _, direction := range []string{capture, deploy} {
		t.Run(direction, func(t *testing.T) {
			f := setup(t)
			f.baseline(t, "example")
			from, to := f.src, f.dest
			if direction == capture {
				from, to = f.dest, f.src
			}
			put(t, filepath.Join(from, "example"), "replacement\n")
			cfg, err := f.config()
			if err != nil {
				t.Fatal(err)
			}
			if err := cfg.openRoots(); err != nil {
				t.Fatal(err)
			}
			defer cfg.closeRoots()
			j, err := openJournal(cfg.home, true)
			if err != nil {
				t.Fatal(err)
			}
			cfg.journal = j
			plan, err := f.plan(cfg, nil, true)
			if err != nil || len(plan) != 1 || plan[0].Action != direction {
				t.Fatalf("plan=%v err=%v", plan, err)
			}
			if err := j.begin(cfg, plan[0], []string{"earlier"}, []string{"later"}); err != nil {
				t.Fatal(err)
			}
			stage := filepath.Join(to, j.current.Stage)
			put(t, filepath.Join(stage, "new"), "replacement\n")
			path := filepath.Join(to, "example")
			original := filepath.Join(stage, "original")
			if err := os.Rename(path, original); err != nil {
				t.Fatal(err)
			}
			j.close()
			// A pre-snapshot record also blocks unrelated writes and restore.
			put(t, filepath.Join(f.src, "unrelated"), "later\n")
			for _, req := range []Request{
				{Command: "sync", Apply: true, Paths: []string{"unrelated"}},
				{Command: "update"},
				{Command: "restore", Apply: true, Paths: []string{"1"}},
			} {
				if _, err := f.Run(req); err == nil || !strings.Contains(err.Error(), "recover") {
					t.Fatalf("legacy record failed to block %s: %v", req.Command, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(f.dest, "unrelated")); !os.IsNotExist(err) {
				t.Fatal("wrote an unrelated file during recovery")
			}
			if err := os.Remove(filepath.Join(f.src, "unrelated")); err != nil {
				t.Fatal(err)
			}
			for _, paths := range [][]string{nil, {"example"}} {
				status, err := f.Run(Request{Command: "status", Paths: paths})
				if err != nil || len(status.Recovery) != 1 || !slices.Equal(status.Recovery[0].Earlier, []string{"earlier"}) ||
					!slices.Equal(status.Recovery[0].Later, []string{"later"}) ||
					len(status.Changes) != 1 || status.Changes[0].Action != review {
					t.Fatalf("lost track of displaced file: %+v, %v", status, err)
				}
			}
			for _, command := range []string{"sync", "recover"} {
				if _, err := f.Run(Request{Command: command, Apply: true, Paths: []string{"example"}}); err == nil {
					t.Fatalf("%s accepted the missing target", command)
				}
				expect(t, original, "original\n")
				expect(t, filepath.Join(stage, "new"), "replacement\n")
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatalf("restored missing file: %v", err)
				}
			}
			// Even identical files do not authorize clearing a retained original.
			put(t, path, "replacement\n")
			if _, err := f.Run(Request{Command: "recover", Apply: true, Paths: []string{"example"}}); err == nil || !strings.Contains(err.Error(), "retained") {
				t.Fatalf("expected review of retained files: %v", err)
			}
			expect(t, original, "original\n")
			if err := os.Rename(stage, filepath.Join(filepath.Dir(to), "saved")); err != nil {
				t.Fatal(err)
			}
			if direction == deploy && runtime.GOOS != "windows" {
				if err := os.Chmod(path, plan[0].mode.Perm()^0o100); err != nil {
					t.Fatal(err)
				}
				if _, err := f.Run(Request{Command: "recover", Apply: true, Paths: []string{"example"}}); err == nil {
					t.Fatal("accepted manually changed permissions")
				}
				if err := os.Chmod(path, plan[0].mode.Perm()); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.Run(Request{Command: "recover", Apply: true, Paths: []string{"example"}}); err != nil {
				t.Fatal(err)
			}
			expect(t, filepath.Join(filepath.Dir(to), "saved", "original"), "original\n")
			if after, err := f.Run(Request{Command: "status"}); err != nil || len(after.Changes)+len(after.Recovery) != 0 {
				t.Fatalf("recovery left %+v: %v", after, err)
			}
		})
	}
}
