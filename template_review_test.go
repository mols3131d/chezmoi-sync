package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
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

	watched := s.probe(t, "observe")
	target := filepath.Join(s.home, path)
	argument := "'" + target + "'"
	separate := preview + "'" + filepath.Join(s.home, "ordinary") + "'"
	for _, tc := range []struct {
		args                     []string
		compact, single, blocked bool
	}{
		{[]string{"status"}, true, false, false},
		{[]string{"status", "-v"}, false, false, false},
		{[]string{"status", "--verbose"}, false, false, false},
		{[]string{"status", target}, false, true, false},
		{[]string{"sync", "--dry-run"}, false, false, true},
		{[]string{"sync", "--apply", path}, false, true, true},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			got := watched.cli(t, tc.args...)
			if tc.blocked {
				if got.code != 1 || !strings.Contains(got.stderr, "review required") {
					t.Fatalf("expected a blocked sync, got %+v", got)
				}
			} else if got.code != 0 || got.stderr != "" {
				t.Fatalf("expected successful status, got %+v", got)
			}
			out := got.stdout
			if !strings.Contains(out, "MM "+path) || !strings.Contains(out, "review  (template edited at home)") ||
				strings.Contains(out+got.stderr, strings.TrimSpace(local)) || strings.Contains(out+got.stderr, "original rendered content") {
				t.Fatalf("incorrect or sensitive report: %+v", got)
			}
			if tc.single {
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
			if strings.Contains(out, hint) || strings.Count(out, "chezmoi diff") != 1 || strings.Count(out, "chezmoi edit") != 1 ||
				(!tc.single && !strings.Contains(out, separate)) {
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
			result.Checked == nil || *result.Checked || strings.Contains(got.stdout, "chezmoi diff") ||
			len(result.Changes) != 1 || !maps.Equal(result.Changes[0], want) {
			t.Fatalf("unexpected JSON report for %v: %+v", args, got)
		}
		if args[0] == "status" && (got.code != 0 || result.Error != "") ||
			args[0] == "sync" && (got.code != 1 || !strings.Contains(result.Error, "review required")) {
			t.Fatalf("unexpected JSON exit or error for %v: %+v", args, got)
		}
	}
	r := s.json(t, "sync", "--dry-run", "--", filepath.Join(s.home, "ordinary"))
	r.expect(t, true, "")
	r.plan(t, "re-add ordinary")

	s.initGit(t)
	s.git(t, "switch", "-c", "local", "--track", "shared")
	checkPreview := func(gitState string, wantPreview bool) {
		t.Helper()
		got := watched.cli(t, "status", "-v", target, "ordinary")
		out := got.stdout
		if got.code != 0 || got.stderr != "" || !slices.Contains(strings.Fields(out), gitState) ||
			!strings.Contains(out, "MM ordinary  re-add") || strings.Contains(out, "MM conflict") ||
			!strings.Contains(out, source) ||
			!strings.Contains(out, "chezmoi diff --reverse -- "+argument) ||
			!strings.Contains(out, "chezmoi edit --apply=false --watch=false -- "+argument) {
			t.Fatalf("unexpected review with %s: %+v", gitState, got)
		}
		if wantPreview && !strings.Contains(out, "Preview separately: "+separate) {
			t.Fatalf("missing separate preview: %s", out)
		}
		if !wantPreview && (strings.Contains(out, "Preview separately:") || strings.Contains(out, preview)) {
			t.Fatalf("unexpected separate preview while behind: %s", out)
		}
	}
	checkPreview("behind=0", true)
	s.git(t, "switch", "shared")
	s.git(t, "commit", "--allow-empty", "-m", "advance upstream without changing files")
	s.git(t, "switch", "local")
	checkPreview("behind=1", false)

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
