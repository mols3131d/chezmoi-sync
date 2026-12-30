package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

// A successful apply must replace the checked name while the guard stays
// open. Writing in place would also overwrite the unmanaged hard link.
func TestGuardedReplacementPreservesOtherNames(t *testing.T) {
	f := setup(t)
	f.baseline(t, "example")
	target := filepath.Join(f.dest, "example")
	alias := filepath.Join(f.dest, "unmanaged")
	if err := os.Link(target, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	put(t, filepath.Join(f.src, "example"), "replacement\n")
	if _, err := f.Run(syncer.Request{Command: "sync", Apply: true}); err != nil {
		t.Fatal(err)
	}
	expect(t, target, "replacement\n")
	expect(t, alias, "original\n")
}
