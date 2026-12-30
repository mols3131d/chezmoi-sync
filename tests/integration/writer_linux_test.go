package integration

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
	"github.com/mols3131d/chezmoi-sync/internal/testenv"

	"golang.org/x/sys/unix"
)

func TestSyncPreservesLinuxMetadata(t *testing.T) {
	for _, action := range []string{"apply", "re-add"} {
		for _, metadata := range []string{"special mode", "xattr"} {
			t.Run(action+"/"+metadata, func(t *testing.T) {
				f := setup(t)
				f.baseline(t, "example")
				from, to := filepath.Join(f.src, "example"), filepath.Join(f.dest, "example")
				if action == "re-add" {
					from, to = to, from
				}
				put(t, from, "proposal\n")
				if metadata == "xattr" {
					testenv.SetAttr(t, to)
				} else {
					info, err := os.Stat(to)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Chmod(to, info.Mode()|os.ModeSticky); err != nil {
						t.Fatal(err)
					}
				}
				before, err := os.Stat(to)
				if err != nil {
					t.Fatal(err)
				}
				r, err := f.Run(syncer.Request{Command: "sync", Apply: true})
				if err == nil || r.Checked || len(r.Changes) != 1 || r.Changes[0].Action != "review" {
					t.Errorf("expected review before replacement, got %+v, %v", r, err)
				}
				after, err := os.Stat(to)
				if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
					t.Fatal("replaced file or changed permissions")
				}
				if metadata == "xattr" {
					buf := make([]byte, 4)
					if _, err := unix.Getxattr(to, "user.test", buf); err != nil || string(buf) != "note" {
						t.Fatal("lost user attribute")
					}
				} else if after.Mode()&os.ModeSticky == 0 {
					t.Fatal("lost sticky bit")
				}
				expect(t, to, "original\n")
				expect(t, from, "proposal\n")
			})
		}
	}
}
