package e2e

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateReview(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	const (
		source  = "dot_config/My App/private_settings file.tmpl"
		path    = ".config/My App/settings file"
		raw     = `{{ "original rendered content" }}`
		local   = "private home edit\n"
		hint    = "Run 'chezmoi-sync status -v' for review steps."
		preview = "chezmoi-sync sync --dry-run -- "
	)
	save(t, s.src, source, raw)
	s.baseline(t, "ordinary", "conflict.tmpl")
	before := s.entryState(t, path)
	if before == "" {
		t.Fatal("missing template baseline")
	}
	save(t, s.home, path, local)
	save(t, s.home, "ordinary", "capture this\n")
	save(t, s.home, "conflict", "home side\n")
	save(t, s.src, "conflict.tmpl", "source side\n")

	watched := s.withChezmoiProbe(t, applyProbe{})
	target := filepath.Join(s.home, path)
	argument := "'" + target + "'"
	for _, tc := range []struct {
		name         string
		args         []string
		compact      bool
		selectedOnly bool
	}{
		{name: "compact status", args: []string{"status"}, compact: true},
		{name: "verbose status", args: []string{"status", "-v"}},
		{name: "status for absolute target", args: []string{"status", target}, selectedOnly: true},
		{name: "sync preview", args: []string{"sync", "--dry-run"}},
		{name: "apply selected template", args: []string{"sync", "--apply", path}, selectedOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := watched.cli(t, tc.args...)
			if got.code != 0 || got.stderr != "" {
				t.Fatalf("expected successful status, got %+v", got)
			}
			out := got.stdout
			if !strings.Contains(out, "MM "+path) || !strings.Contains(out, "review  (template edited at home)") ||
				strings.Contains(out+got.stderr, strings.TrimSpace(local)) || strings.Contains(out+got.stderr, "original rendered content") {
				t.Fatalf("incorrect or sensitive report: %+v", got)
			}
			if tc.selectedOnly {
				if strings.Contains(out, "MM ordinary") || strings.Contains(out, "MM conflict") || strings.Contains(out, preview) {
					t.Fatalf("expanded explicit selection: %s", out)
				}
			} else if !strings.Contains(out, "MM ordinary") || !strings.Contains(out, "re-add") ||
				!strings.Contains(out, "MM conflict") || !strings.Contains(out, "both changed") {
				t.Fatalf("lost distinction between MM entries: %s", out)
			}
			if tc.compact {
				if strings.Count(out, hint) != 1 || strings.Contains(out, source) || strings.Contains(out, "chezmoi diff") ||
					strings.Contains(out, "chezmoi edit") || strings.Contains(out, preview) {
					t.Fatalf("unexpected compact list: %s", out)
				}
				return
			}
			for _, want := range []string{
				"Home file and template preserved.", source,
				"chezmoi diff --reverse -- " + argument,
				"chezmoi edit --apply=false --watch=false -- " + argument,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in %s", want, out)
				}
			}
			if strings.Contains(out, hint) || strings.Count(out, "chezmoi diff") != 1 || strings.Count(out, "chezmoi edit") != 1 {
				t.Fatalf("unexpected review commands: %s", out)
			}
		})
	}

	absolute := watched.cli(t, "status", path, "-v", "-p", "absolute")
	if absolute.code != 0 || absolute.stderr != "" ||
		!strings.Contains(absolute.stdout, "MM "+target+"  review") ||
		!strings.Contains(absolute.stdout, "chezmoi diff --reverse -- "+argument) ||
		!strings.Contains(absolute.stdout, "chezmoi edit --apply=false --watch=false -- "+argument) ||
		strings.Contains(absolute.stdout, preview) {
		t.Fatalf("unexpected absolute review or expanded selection: %+v", absolute)
	}

	for _, args := range [][]string{{"status", "--json", "--verbose", path}, {"sync", "--json", "--apply", path}} {
		got := watched.cli(t, args...)
		var result struct {
			Changes []map[string]string
			Checked *bool
			Error   string
		}
		want := map[string]string{
			"path": path, "status": "MM", "action": "review",
			"reason": "home edit of a template; edit the source template",
		}
		if err := json.Unmarshal([]byte(got.stdout), &result); err != nil || got.stderr != "" ||
			result.Checked == nil || *result.Checked != (args[0] == "sync") || strings.Contains(got.stdout, "chezmoi diff") ||
			len(result.Changes) != 1 || !maps.Equal(result.Changes[0], want) {
			t.Fatalf("unexpected JSON report for %v: %+v", args, got)
		}
		if got.code != 0 || result.Error != "" {
			t.Fatalf("unexpected JSON exit or error for %v: %+v", args, got)
		}
	}
	r := s.json(t, "sync", "--dry-run", "--", filepath.Join(s.home, "ordinary"))
	r.expect(t, true, "")
	r.plan(t, "re-add ordinary")

	for call := range strings.Lines(watched.calls(t)) {
		switch strings.TrimSpace(call) {
		case "edit", "diff", "state set", "re-add", "apply":
			t.Fatalf("unexpected chezmoi command during review: %s", call)
		}
	}
	checkFile(t, s.src, "ordinary", "before\n")
	checkFile(t, s.src, source, raw)
	checkFile(t, s.home, path, local)
	if s.entryState(t, path) != before {
		t.Error("review changed the template baseline")
	}
}
