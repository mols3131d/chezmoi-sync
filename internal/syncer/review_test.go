package syncer

import (
	"path/filepath"
	"testing"
)

func TestTemplateReviewMapping(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_file.tmpl")
	cfg := config{WorkingTree: f.src}
	item := Change{Status: "MM", file: managedFile{
		Absolute:       filepath.Join(f.dest, ".file"),
		SourceAbsolute: filepath.Join(f.src, "dot_file.tmpl"),
	}}
	rendered := targetEntry{Contents: "original\n"}
	target := []byte(rendered.Contents)
	if got := f.templateReview(cfg, item, rendered, target); got.Kind != TemplateEdit || got.Source != "dot_file.tmpl" {
		t.Fatalf("verified mapping: %+v", got)
	}
	for _, tc := range []struct{ source, status, output string }{
		{"other.tmpl", "MM", rendered.Contents},
		{"dot_file.tmpl", " M", rendered.Contents},
		{"dot_file.tmpl", "MM", "inconsistent render"},
	} {
		item.file.SourceAbsolute = filepath.Join(f.src, tc.source)
		item.Status = tc.status
		if got := f.templateReview(cfg, item, rendered, []byte(tc.output)); got.Kind != UnconfirmedTemplate || got.Source != "" {
			t.Errorf("unexpected guidance for %+v: %+v", tc, got)
		}
	}
}

func TestTemplateReviewPermissions(t *testing.T) {
	base := entry{Type: "file", ContentsSHA256: digest([]byte("old")), Mode: 0o644}
	for _, homeChanged := range []bool{true, false} {
		item := Change{
			Status: "MM", home: digest([]byte("new")), target: base.ContentsSHA256,
			file: managedFile{SourceAbsolute: "file.tmpl"}, mode: base.Mode, homeMode: base.Mode,
		}
		if homeChanged {
			item.homeMode = 0o444
		} else {
			item.mode = 0o444
		}
		action, reason := item.decision(base, true)
		if action != review || item.Review.Kind != TemplatePermissions || reason != "home edit of a template; edit the source template" {
			t.Errorf("wrong permission review: %s %q %+v", action, reason, item.Review)
		}
	}
}
