package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
)

func TestSyncUsesExistingChezmoiSettings(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "incoming", "personal")
	save(t, s.src, "incoming", "source edit\n")
	s.initGit(t)
	hookState := filepath.Join(s.root, "hook-output")
	save(t, s.home, ".config/chezmoi/chezmoi.toml", fmt.Sprintf(`[git]
autoAdd = true
[hooks.apply.post]
command = "git"
args = ["config", "--file", %q, "fixture.hook", "ran"]
`, filepath.ToSlash(hookState)))
	save(t, s.home, "personal", "home edit\n")
	save(t, s.home, ".chezmoi-sync/snapshots/kept", "existing backup data\n")

	preview := s.json(t, "sync")
	preview.expect(t, true, "")
	preview.plan(t, "apply incoming", "re-add personal")
	wantMissing(t, s.root, "hook-output")
	s.json(t, "sync", "--apply").expect(t, true, "", "incoming", "personal")
	checkFile(t, s.home, "incoming", "source edit\n")
	checkFile(t, s.src, "personal", "home edit\n")
	if v := s.tool(t, "git", "config", "--file", hookState, "fixture.hook"); v != "ran" {
		t.Fatalf("apply did not run the user's hook: %q", v)
	}
	if staged := s.git(t, "diff", "--cached", "--name-only"); staged != "personal" {
		t.Fatalf("native re-add did not honor git.autoAdd: %q", staged)
	}
	checkFile(t, s.home, ".chezmoi-sync/snapshots/kept", "existing backup data\n")
	wantMissing(t, s.home, ".chezmoi-sync/lock")
	s.mustStatus(t).plan(t)
}

func TestSyncStopsWhenNativeWriteFails(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "a", "b", "c")
	for _, name := range []string{"a", "b", "c"} {
		save(t, s.src, name, "incoming\n")
	}
	result := s.probe(t, "fail-write").json(t, "sync", "--apply")
	result.expect(t, true, "chezmoi apply", "a")
	if !slices.Equal(result.Failed, []string{"b"}) || !slices.Equal(result.Skipped, []string{"c"}) {
		t.Fatalf("unexpected partial result: %+v", result)
	}
	checkFile(t, s.home, "a", "incoming\n")
	checkFile(t, s.home, "b", "before\n")
	checkFile(t, s.home, "c", "before\n")
	wantMissing(t, s.home, ".chezmoi-sync")
}

func TestSyncRechecksCaptureAfterAnEarlierWrite(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "a", "b")
	save(t, s.src, "a", "source edit\n")
	save(t, s.home, "b", "home edit\n")
	probe := s.probe(t, "change-next-source")
	probe.env = append(probe.env, "TEST_SYNC_EDIT_TARGET="+filepath.Join(s.src, "b"))
	result := probe.json(t, "sync", "--apply")
	result.expect(t, true, "changed since planning", "a")
	if !slices.Equal(result.Failed, []string{"b"}) {
		t.Fatalf("unexpected changed-file result: %+v", result)
	}
	checkFile(t, s.home, "a", "source edit\n")
	checkFile(t, s.home, "b", "home edit\n")
	checkFile(t, s.src, "b", "concurrent source edit\n")
}

func TestSyncReportsAnEarlierWriteChangedByALaterCommand(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "a", "b", "c")
	for _, name := range []string{"a", "b", "c"} {
		save(t, s.src, name, "incoming\n")
	}
	save(t, s.home, "b", "local conflict\n")

	probe := s.probe(t, "change-earlier-home")
	probe.env = append(probe.env, "TEST_SYNC_EDIT_TARGET="+filepath.Join(s.home, "a"))
	result := probe.json(t, "sync", "--apply")
	result.expect(t, true, "home file does not match the plan", "c")
	if !slices.Equal(result.Unverified, []string{"a"}) || !slices.Equal(result.Skipped, []string{"b"}) || len(result.Failed) != 0 {
		t.Fatalf("unexpected results: %+v", result)
	}
	checkFile(t, s.home, "a", "changed by later command\n")
	checkFile(t, s.home, "b", "local conflict\n")
	checkFile(t, s.src, "b", "incoming\n")
	checkFile(t, s.home, "c", "incoming\n")
}

func TestSyncRejectsAnExternalAddedBetweenWrites(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	s.baseline(t, "a", "b")
	save(t, s.src, "a", "first\n")
	save(t, s.src, "b", "second\n")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer server.Close()

	probe := s.probe(t, "add-external")
	probe.env = append(probe.env,
		"TEST_SYNC_EDIT_TARGET="+filepath.Join(s.src, ".chezmoiexternal.toml"),
		fmt.Sprintf("TEST_SYNC_EXTERNAL=[extra]\ntype='archive'\nurl='%s/archive.tar.gz'\n", server.URL),
	)
	result := probe.json(t, "sync", "--apply")
	result.expect(t, true, "external manifest", "a")
	checkFile(t, s.home, "a", "first\n")
	checkFile(t, s.home, "b", "before\n")
	if requests.Load() != 0 {
		t.Fatal("mapping discovery attempted an external download after the first write")
	}
}
