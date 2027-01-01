package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestReportShowsPartialResult(t *testing.T) {
	root := t.TempDir()
	r := syncer.Report{
		Checked: true, Error: "chezmoi apply failed",
		Applied: []string{"applied"}, Unverified: []string{"uncertain"},
		Failed: []string{"failed"}, Skipped: []string{"skipped"},
	}
	var out, diag bytes.Buffer
	printReport(&out, &diag, r, reportOptions{command: "sync", destDir: root, apply: true})
	for _, want := range []string{
		"applied: " + filepath.Join(root, "applied"),
		"written, recheck: " + filepath.Join(root, "uncertain"),
		"failed: " + filepath.Join(root, "failed"),
		"skipped: " + filepath.Join(root, "skipped"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
	if diag.String() != "chezmoi-sync: chezmoi apply failed\n" {
		t.Fatalf("unexpected error: %s", diag.String())
	}
}
