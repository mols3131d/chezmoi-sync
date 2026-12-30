package integration

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestJournalOutsideCheckout(t *testing.T) {
	f := setup(t)
	state := filepath.Join(f.dest, ".chezmoi-sync")
	if err := os.Rename(f.src, state); err != nil {
		t.Fatal(err)
	}
	f.src = state
	f.configure(t, "")
	put(t, filepath.Join(state, "example"), "proposal\n")
	if _, err := f.Run(syncer.Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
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
	state := filepath.Join(f.dest, ".chezmoi-sync")
	put(t, filepath.Join(state, "example"), "proposal\n")
	put(t, filepath.Join(f.src, ".chezmoiroot"), "root\n")
	if err := os.Symlink(state, filepath.Join(f.src, "root")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink permission: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := f.Run(syncer.Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected effective source overlap rejection: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(state, "lock")); !os.IsNotExist(err) {
		t.Fatal("wrote a lock inside the resolved source")
	}
	put(t, filepath.Join(f.src, ".chezmoiroot"), "root/missing\n")
	if _, err := f.Run(syncer.Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("expected overlap through existing parent of absent source: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(state, "lock")); !os.IsNotExist(err) {
		t.Fatal("created a lock before checking the missing source")
	}
}
