package main

import (
	"encoding/json"
	"strings"
	"testing"
)

type commandReport struct {
	report
	Snapshots []struct {
		Index      int
		ID, Status string
	}
}

// Exercise a trailing --json, including after a nested command's selector.
func (s sandbox) trailingJSON(t *testing.T, args ...string) commandReport {
	t.Helper()
	out := s.cli(t, append(args, "--json")...)
	var r commandReport
	if err := json.Unmarshal([]byte(out.stdout), &r); err != nil || out.stderr != "" || r.Checked == nil ||
		(out.code != 0 && out.code != 1) || (out.code == 1) != (r.Error != "") {
		t.Fatalf("%v --json: invalid report or streams (exit %d, JSON error %v)", args, out.code, err)
	}
	return r
}

func TestCLICommands(t *testing.T) {
	bin := buildCLI(t)
	t.Run("literal option and snapshot listing", func(t *testing.T) {
		t.Parallel()
		s := newSandbox(t, bin)
		save(t, s.src, "--apply", "literal\n")
		save(t, s.src, "other", "pending\n")
		if got := s.cli(t); got != s.cli(t, "status") || got.code != 0 || !strings.Contains(got.stdout, "--apply") {
			t.Fatal("default command did not show status for the literal path")
		}
		preview := s.json(t, "sync", "--", "--apply")
		preview.expect(t, true, "")
		preview.plan(t, "apply --apply")
		wantMissing(t, s.home, "--apply")

		list := s.probe(t, "observe")
		empty := list.trailingJSON(t, "snapshot", "list")
		empty.expect(t, false, "")
		if len(empty.Snapshots) != 0 || len(empty.Changes) != 0 {
			t.Fatal("expected an empty snapshot list despite pending changes")
		}
		wantMissing(t, s.home, ".chezmoi-sync")

		s.trailingJSON(t, "sync", "other", "--apply").expect(t, true, "", "other")
		checkFile(t, s.home, "other", "pending\n")
		wantMissing(t, s.home, "--apply")
		got := list.trailingJSON(t, "snapshot", "list")
		got.expect(t, false, "")
		ids := snapshotIDs(t, s)
		if len(ids) != 1 || len(got.Snapshots) != 1 || got.Snapshots[0].ID != ids[0] ||
			got.Snapshots[0].Index != 1 || got.Snapshots[0].Status != "complete" || len(got.Changes) != 0 {
			t.Fatalf("unexpected list for %v: %+v", ids, got)
		}
		out := list.cli(t, "snapshot", "list")
		if out.code != 0 || out.stderr != "" || !strings.Contains(out.stdout, ids[0]) || strings.Contains(out.stdout, "No pending") {
			t.Fatalf("unexpected snapshot output: %+v", out)
		}
		for _, call := range strings.Fields(list.calls(t)) {
			if call == "managed" || call == "status" {
				t.Fatalf("snapshot list invoked chezmoi %s", call)
			}
		}
	})

	t.Run("shared restore confirmation", func(t *testing.T) {
		requireReplacement(t)
		t.Parallel()
		s := newSandbox(t, bin)
		s.baseline(t, "a")
		save(t, s.src, "a", "edited\n")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		save(t, s.home, "a", "later\n")
		preview := s.trailingJSON(t, "snapshot", "restore", "1")
		preview.expect(t, true, "")
		id := preview.RestoreID
		if id == "" || preview.RestoreApplied || len(preview.LaterEdits) != 1 || preview.LaterEdits[0] != "a" {
			t.Fatalf("unexpected restore preview: %+v", preview)
		}
		checkFile(t, s.home, "a", "later\n")
		s.json(t, "restore", "--apply", id).expect(t, true, "later edits")
		save(t, s.home, "a", "after preview\n")
		s.trailingJSON(t, "snapshot", "restore", "--apply", id, "--force").expect(t, false, "changed after restore preview")
		checkFile(t, s.home, "a", "after preview\n")
		s.json(t, "restore", id).expect(t, true, "")
		applied := s.trailingJSON(t, "snapshot", "restore", id, "--apply", "--force")
		applied.expect(t, true, "")
		if !applied.RestoreApplied || applied.RestoreID != id {
			t.Fatal("nested restore did not apply the legacy preview")
		}
		checkFile(t, s.home, "a", "before\n")
	})
}
