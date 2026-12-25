package syncer

import (
	"os"
	"testing"
)

func TestCapturePermissions(t *testing.T) {
	base := entry{Type: "file", Mode: 0o644, ContentsSHA256: digest([]byte("baseline"))}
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
			item := Change{
				Status: "MM", home: digest([]byte("edited")), target: base.ContentsSHA256,
				homeMode: tc.home, mode: tc.target,
			}
			if got, reason := item.decision(base, true); got != tc.action {
				t.Fatalf("got %s (%s), want %s", got, reason, tc.action)
			}
		})
	}
}

func TestDecision(t *testing.T) {
	base := digest([]byte("last applied"))
	home := digest([]byte("home edit"))
	source := digest([]byte("source edit"))

	for _, tc := range []struct {
		name, status, home, target, baseline, file, want string
	}{
		{"home edit", "MM", home, base, base, "file", capture},
		{"source edit", " M", base, source, base, "file", deploy},
		{"new file", " A", "", source, "", "file", deploy},
		{"two edits", "MM", home, source, base, "file", review},
		{"local template edit", "MM", home, base, base, "file.tmpl", review},
		{"new template output", " M", base, source, base, "file.tmpl", deploy},
		{"pre-existing file", " M", home, source, "", "file", review},
		{"missing local file", "DA", "", source, base, "file", review},
		{"empty existing file", " M", digest(nil), source, "", "file", review},
		{"metadata only", "MM", base, base, base, "file", review},
		{"unknown status for a home edit", " M", home, base, base, "file", review},
		{"added over a deleted baseline", " A", "", source, base, "file", review},
		{"unusable baseline", "MM", home, base, "truncated", "file", review},
		{"empty home edit", "MM", digest(nil), base, base, "file", capture},
		{"source replaces empty file", " M", digest(nil), source, digest(nil), "file", deploy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := Change{Status: tc.status, home: tc.home, target: tc.target, file: managedFile{SourceAbsolute: tc.file}}
			last := entry{Type: "file", ContentsSHA256: tc.baseline}
			if got, reason := item.decision(last, tc.baseline != ""); got != tc.want {
				t.Fatalf("got %s (%s), want %s", got, reason, tc.want)
			}
		})
	}
}
