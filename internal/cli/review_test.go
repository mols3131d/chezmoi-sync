package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestReviewReport(t *testing.T) {
	var out, diag bytes.Buffer
	opts := reportOptions{command: "status"}
	r := syncer.Report{
		Git:       &syncer.Repository{Dirty: true},
		Snapshots: []syncer.SnapshotInfo{{ID: "old", Status: "complete"}},
	}
	printReport(&out, &diag, r, opts)
	if out.Len() != 0 || diag.Len() != 0 {
		t.Fatalf("clean status: %q / %q", out.String(), diag.String())
	}
	r.Changes = []syncer.Change{
		{Status: " M", Path: ".bashrc", Action: "apply", Reason: "source changed"},
		{Status: "MM", Path: ".gitconfig", Action: "review", Review: syncer.ReviewInfo{Kind: syncer.TemplateEdit}},
		{Status: "MM", Path: "other", Action: "review", Review: syncer.ReviewInfo{Kind: syncer.BothChanged}},
		{Status: "??", Path: "pending", Action: "review", Reason: "unfinished sync; inspect with recover"},
	}
	printReport(&out, &diag, r, opts)
	want := " M .bashrc  apply\nMM .gitconfig  review  (template edited at home)\n" +
		"MM other  review  (both changed)\n?? pending  review  (unfinished sync; inspect with recover)\n" +
		"\nRun 'chezmoi-sync status -v' for review steps.\n"
	if out.String() != want || diag.Len() != 0 {
		t.Fatalf("compact status: %q / %q", out.String(), diag.String())
	}
	out.Reset()
	opts.targets = 4
	printReport(&out, &diag, r, opts)
	if strings.Contains(out.String(), "status -v") || strings.Count(out.String(), "Add -v before the selected paths") != 1 {
		t.Errorf("unexpected hint for selection: %q", out.String())
	}
}

func TestReviewRequiresEvidence(t *testing.T) {
	var out, diag bytes.Buffer
	r := syncer.Report{
		Git:         &syncer.Repository{Conflicted: true},
		Interrupted: "restore interrupted",
		Recovery:    []syncer.Recovery{{Path: "unfinished", Action: "apply"}},
		Changes: []syncer.Change{
			{Status: "MM", Path: "unknown", Action: "review", Reason: "no usable baseline"},
			{Status: "MM", Path: "misleading", Action: "review", Reason: "home edit of a template; edit the source template"},
			{Status: "MM", Path: "remapped", Action: "review", Review: syncer.ReviewInfo{Kind: syncer.UnconfirmedTemplate}},
		},
	}
	printReport(&out, &diag, r, reportOptions{command: "sync"})
	for _, want := range []string{"conflicted=true", "restore interrupted", "unfinished apply:", "no usable baseline", "unconfirmed"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
	for _, unwanted := range []string{"template edited at home", "chezmoi diff", "chezmoi edit", "--dry-run"} {
		if strings.Contains(out.String(), unwanted) {
			t.Errorf("unexpected %q in %q", unwanted, out.String())
		}
	}
}

func TestCommandTarget(t *testing.T) {
	for _, tc := range []struct {
		path       string
		powershell bool
		want       string
	}{
		{`/home/me/a'b $x;$(id)&`, false, `'/home/me/a'\''b $x;$(id)&'`},
		{`C:\My Files\a'b $x;$(id)&’s`, true, `'C:\My Files\a''b $x;$(id)&’’s'`},
		{"/home/me/a\nb", false, ""},
		{"C:\\bad\rname", true, ""},
	} {
		if got := commandTarget(tc.path, tc.powershell); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
