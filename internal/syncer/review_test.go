package syncer

import (
	"path/filepath"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

func TestTemplateReviewMapping(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_file.tmpl")
	cfg := chezmoi.Config{WorkingTree: f.src}
	item := Change{Status: "MM", Observation: chezmoi.Observation{File: chezmoi.ManagedFile{
		Absolute:       filepath.Join(f.dest, ".file"),
		SourceAbsolute: filepath.Join(f.src, "dot_file.tmpl"),
	}}}
	if got := f.templateReview(cfg, item, true); got.Kind != TemplateEdit || got.Source != "dot_file.tmpl" {
		t.Fatalf("verified mapping: %+v", got)
	}
	for _, tc := range []struct {
		source, status    string
		renderMatchesDump bool
	}{
		{"other.tmpl", "MM", true},
		{"dot_file.tmpl", " M", true},
		{"dot_file.tmpl", "MM", false},
	} {
		item.File.SourceAbsolute = filepath.Join(f.src, tc.source)
		item.Status = tc.status
		if got := f.templateReview(cfg, item, tc.renderMatchesDump); got.Kind != UnconfirmedTemplate || got.Source != "" {
			t.Errorf("unexpected guidance for %+v: %+v", tc, got)
		}
	}
}

func TestTemplateReviewPermissions(t *testing.T) {
	base := chezmoi.Entry{Type: "file", ContentsSHA256: chezmoi.Digest([]byte("old")), Mode: 0o644}
	for _, homeChanged := range []bool{true, false} {
		item := Change{Status: "MM", base: base}
		observed := chezmoi.FileInspection{
			Observation: chezmoi.Observation{
				HomeDigest: chezmoi.Digest([]byte("new")), TargetDigest: base.ContentsSHA256,
				File: chezmoi.ManagedFile{SourceAbsolute: "file.tmpl"}, Mode: base.Mode, HomeMode: base.Mode,
			},
		}
		if homeChanged {
			observed.HomeMode = 0o444
		} else {
			observed.Mode = 0o444
		}
		action, reason := (Client{}).decide(chezmoi.Config{}, &item, observed, true)
		if action != review || item.Review.Kind != TemplatePermissions || reason != "home edit of a template; edit the source template" {
			t.Errorf("wrong permission review: %s %q %+v", action, reason, item.Review)
		}
	}
}
