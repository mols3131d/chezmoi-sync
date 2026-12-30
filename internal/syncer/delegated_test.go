package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Make a competing edit after preparation, bypassing the outer checks
// deliberately to test chezmoi's isolated conflict baseline itself.
func TestDelegatedApplyConflict(t *testing.T) {
	for _, change := range []string{"create", "edit", "delete"} {
		t.Run(change, func(t *testing.T) {
			f := setup(t)
			target := filepath.Join(f.dest, "private_example")
			cfg := config{journal: &journal{}}
			item := Change{Action: deploy, file: managedFile{Absolute: target}}
			var old entry
			if change != "create" {
				put(t, target, "before")
				info, err := os.Stat(target)
				if err != nil {
					t.Fatal(err)
				}
				old = entry{Type: "file", Mode: info.Mode().Perm(), ContentsSHA256: digest([]byte("before"))}
			}
			writer, err := prepareInstallation(t.TempDir(), target, cfg, item, []byte("proposal"), 0o600, old)
			if err != nil {
				t.Fatal(err)
			}
			if change == "delete" {
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
			} else {
				put(t, target, "concurrent")
			}
			if err := writer.applyLiteral(nil, target); err == nil {
				t.Fatal("apply accepted a changed destination")
			}
			if change == "delete" {
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					t.Fatalf("recreated deleted file: %v", err)
				}
			} else {
				expect(t, target, "concurrent")
			}
		})
	}
}

func TestDelegatedCaptureRollback(t *testing.T) {
	t.Run("live", func(t *testing.T) { checkCaptureMismatch(t, false) })
	t.Run("private", func(t *testing.T) { checkCaptureMismatch(t, true) })
}

func checkCaptureMismatch(t *testing.T, staged bool) {
	f := setup(t)
	f.baseline(t, "example")
	home, source := filepath.Join(f.dest, "example"), filepath.Join(f.src, "example")
	put(t, home, "checked")
	cfg, err := f.config()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.openRoots(); err != nil {
		t.Fatal(err)
	}
	defer cfg.closeRoots()
	cfg.journal, err = openJournal(cfg.home, true)
	if err != nil {
		t.Fatal(err)
	}
	defer cfg.journal.close()
	plan, err := f.plan(cfg, nil, true)
	if err != nil || len(plan) != 1 || plan[0].Action != capture {
		t.Fatalf("expected a capture, got %v, %v", plan, err)
	}
	item := plan[0]
	cfg.journal.snapshot, err = f.beginSnapshot(cfg, snapshotWrites(plan))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.journal.begin(cfg, item.journalWrite(), nil, nil); err != nil {
		t.Fatal(err)
	}
	before := entry{Type: "file", Mode: item.sourceMode, ContentsSHA256: item.target}
	mode := cfg.journal.current.SourceMode
	work := t.TempDir()
	applyPath := source
	if staged {
		applyPath, err = stageOriginal(work, source, before)
		if err != nil {
			t.Fatal(err)
		}
	}
	writer, err := prepareInstallation(work, applyPath, cfg, item, []byte("checked"), mode, before)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a writer returning success with a different installation.
	private, err := writer.config()
	if err != nil {
		t.Fatal(err)
	}
	names, err := os.ReadDir(private.SourceDir)
	if err != nil || len(names) != 1 {
		t.Fatalf("expected one isolated source, got %v, %v", names, err)
	}
	put(t, filepath.Join(private.SourceDir, names[0].Name()), "unexpected")
	err = f.installChecked(cfg, item, writer, applyPath, cfg.checkout, mode, nil)
	want := "rolled back"
	if staged {
		want = "private apply output"
		expect(t, applyPath, "unexpected")
	}
	if !errors.Is(err, errChanged) || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected %q, got %v", want, err)
	}
	expect(t, source, "original\n")
	expect(t, home, "checked")
	if err := f.checkBaseline(home, *item.base); err != nil {
		t.Fatal(err)
	}

	if staged {
		return
	}

	// The private state still identifies the unexpected output. A later
	// save must survive, even though it too differs from the scanned bytes.
	put(t, source, "later")
	later := entry{Type: "file", Mode: mode, ContentsSHA256: digest([]byte("later"))}
	if err := f.rollbackCapture(cfg, item, writer, cfg.checkout, later); !errors.Is(err, errBaseline) {
		t.Fatalf("expected refusal to overwrite an unrelated save, got %v", err)
	}
	expect(t, source, "later")
	if err := f.checkBaseline(home, *item.base); err != nil {
		t.Fatal(err)
	}
}
