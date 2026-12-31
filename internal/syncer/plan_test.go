package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

func TestCapturePermissions(t *testing.T) {
	base := chezmoi.Entry{Type: "file", Mode: 0o644, ContentsSHA256: chezmoi.Digest([]byte("baseline"))}
	root := t.TempDir()
	for _, tc := range []struct {
		name         string
		home, target os.FileMode
		action       string
	}{
		{"unchanged permissions", 0o644, 0o644, capture},
		{"read-only home", 0o444, 0o644, review},
		{"read-only target", 0o644, 0o444, review},
		{"both changed", 0o444, 0o444, review},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := Change{Status: "MM", base: base}
			observed := chezmoi.FileInspection{
				Observation: chezmoi.Observation{
					File:       chezmoi.ManagedFile{SourceAbsolute: filepath.Join(root, "file")},
					HomeDigest: chezmoi.Digest([]byte("edited")), TargetDigest: base.ContentsSHA256,
					SourceDigest: base.ContentsSHA256,
					HomeMode:     tc.home, Mode: tc.target,
				},
				HomeContents: []byte("edited"),
			}
			if got, reason := (Client{}).decide(chezmoi.Config{WorkingTree: root}, &item, observed, true); got != tc.action {
				t.Fatalf("got %s (%s), want %s", got, reason, tc.action)
			}
		})
	}
}

func TestDecision(t *testing.T) {
	root := t.TempDir()
	base := chezmoi.Digest([]byte("last applied"))
	home := chezmoi.Digest([]byte("home edit"))
	source := chezmoi.Digest([]byte("source edit"))

	for _, tc := range []struct {
		name, status, home, target, baseline, file, want string
	}{
		{"home edit", "MM", home, base, base, "file", capture},
		{"source edit", " M", base, source, base, "file", deploy},
		{"new file", " A", "", source, "", "file", deploy},
		{"two edits", "MM", home, source, base, "file", review},
		{"local template edit", "MM", home, base, base, "file.tmpl", review},
		{"new template output", " M", base, source, base, "file.tmpl", review},
		{"new template file", " A", "", source, "", "file.tmpl", review},
		{"pre-existing file", " M", home, source, "", "file", review},
		{"missing local file", "DA", "", source, base, "file", review},
		{"empty existing file", " M", chezmoi.Digest(nil), source, "", "file", review},
		{"metadata only", "MM", base, base, base, "file", review},
		{"unknown status for a home edit", " M", home, base, base, "file", review},
		{"added over a deleted baseline", " A", "", source, base, "file", review},
		{"unusable baseline", "MM", home, base, "truncated", "file", review},
		{"empty home edit", "MM", chezmoi.Digest(nil), base, base, "file", review},
		{"edit under exact directory", "MM", home, base, base, "exact_sub/file", review},
		{"source replaces empty file", " M", chezmoi.Digest(nil), source, chezmoi.Digest(nil), "file", deploy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := Change{Status: tc.status, base: chezmoi.Entry{Type: "file", ContentsSHA256: tc.baseline}}
			observed := chezmoi.FileInspection{
				Observation: chezmoi.Observation{
					File:         chezmoi.ManagedFile{SourceAbsolute: filepath.Join(root, tc.file)},
					HomeDigest:   tc.home,
					TargetDigest: tc.target,
					SourceDigest: tc.target,
				},
			}
			if tc.home == home {
				observed.HomeContents = []byte("home edit")
			}
			if got, reason := (Client{}).decide(chezmoi.Config{WorkingTree: root}, &item, observed, tc.baseline != ""); got != tc.want {
				t.Fatalf("got %s (%s), want %s", got, reason, tc.want)
			}
		})
	}
}

// The filesystem is real. These entries must be rejected before rendering.
func TestInspectUnsafeEntries(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(root, "blocker"), "parent is a file")
	for _, tc := range []struct {
		path, status, source, reason string
	}{
		{"directory", " M", "directory", "not a regular file"},
		{"blocker/child", " A", "child", "parent directory"},
		{"removed", " D", "removed", "removal"},
		{"missing", "DA", "missing", "deleted at home"},
		{"special", " M", "modify_special", "special source"},
		{"created", " A", "create_created", "special source"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			item := Change{
				Path: tc.path, Status: tc.status, Action: review,
				Observation: chezmoi.Observation{File: chezmoi.ManagedFile{Absolute: filepath.Join(root, tc.path), SourceAbsolute: filepath.Join(root, tc.source)}},
			}
			err := (Client{}).inspect(chezmoi.Config{DestDir: root, WorkingTree: root}, &item, false)
			if err != nil || item.Action != review || !strings.Contains(item.Reason, tc.reason) {
				t.Fatalf("expected review for %q, got %s (%s), %v", tc.reason, item.Action, item.Reason, err)
			}
		})
	}
	item := Change{Path: "expected", Status: " A", Observation: chezmoi.Observation{File: chezmoi.ManagedFile{Absolute: filepath.Join(root, "other")}}}
	if err := (Client{}).inspect(chezmoi.Config{DestDir: root, WorkingTree: root}, &item, false); err == nil || !strings.Contains(err.Error(), "inconsistent") {
		t.Fatalf("inconsistent destination accepted or wrong error: %v", err)
	}
}
