//go:build linux || windows

package integration

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
	"github.com/mols3131d/chezmoi-sync/internal/testenv"
)

func TestSyncRefusesOpenWriter(t *testing.T) {
	for _, action := range []string{"apply", "re-add"} {
		t.Run(action, func(t *testing.T) {
			f := setup(t)
			f.baseline(t, "example")
			from, to := filepath.Join(f.src, "example"), filepath.Join(f.dest, "example")
			if action == "re-add" {
				from, to = to, from
			}
			put(t, from, "proposal\n")
			editor := testenv.OpenWriter(t, to)
			r, err := f.Run(syncer.Request{Command: "sync", Apply: true})
			if err == nil || !strings.Contains(err.Error(), "cannot guard against concurrent writes") ||
				!r.Checked || !slices.Equal(r.Failed, []string{"example"}) || len(r.Applied) != 0 ||
				len(r.Unverified) != 0 || len(r.Recovery) != 0 {
				t.Fatalf("expected a pre-write conflict, got %+v, %v", r, err)
			}
			expect(t, to, "original\n")
			if _, err := editor.WriteAt([]byte("new edit\n"), 0); err != nil {
				t.Fatal(err)
			}
			expect(t, to, "new edit\n")
			expect(t, from, "proposal\n")
			status, err := f.Run(syncer.Request{Command: "status"})
			if err != nil || len(status.Recovery) != 0 || len(status.Changes) != 1 || status.Changes[0].Action != "review" {
				t.Fatalf("expected review of both edits, got %+v, %v", status, err)
			}
		})
	}
}
