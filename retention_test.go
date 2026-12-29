package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSnapshotConfiguredRetention(t *testing.T) {
	requireReplacement(t)
	s := newSandbox(t, buildCLI(t))
	const setting = ".chezmoi-sync/snapshot-retention"
	save(t, s.home, setting, "4\r\n")
	s.baseline(t, "a", "b")
	save(t, s.home, "b", "unselected\n")
	for i := 1; i <= 5; i++ {
		save(t, s.src, "a", fmt.Sprintf("value %d\n", i))
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	}
	ids := snapshotIDs(t, s)
	if len(ids) != 4 {
		t.Fatalf("want four snapshots after rotation, got %v", ids)
	}
	listed := s.trailingJSON(t, "snapshot", "list")
	listed.expect(t, false, "")
	if len(listed.Snapshots) != 4 || listed.Snapshots[3].Index != 4 || listed.Snapshots[3].ID != ids[0] {
		t.Fatalf("unexpected snapshot list after rotation: %+v", listed.Snapshots)
	}
	preview := s.trailingJSON(t, "-n", "snapshot", "restore", "4")
	if preview.Error != "" || preview.RestoreApplied || preview.RestoreID != ids[0] {
		t.Fatalf("unexpected fourth snapshot preview: %+v", preview)
	}
	action := restoreAction{Path: "a", Home: "replace", Source: "replace", Baseline: "set", LaterEdit: true}
	if id := s.previewRestore(t, "4", action); id != ids[0] {
		t.Fatalf("position 4 selected %q, want %q", id, ids[0])
	}

	// Shrinking the window also revokes access by ID after a valid preview.
	save(t, s.home, setting, "1")
	s.json(t, "restore", "--apply", "--force", ids[0]).expect(t, false, "unknown snapshot")
	s.json(t, "restore", "2").expect(t, false, "unknown snapshot")
	s.json(t, "restore", ids[2]).expect(t, false, "unknown snapshot")
	var status struct {
		Snapshots []struct {
			Index int
			ID    string
		}
	}
	if err := json.Unmarshal([]byte(s.tool(t, s.bin, "status", "--json")), &status); err != nil {
		t.Fatal(err)
	}
	if len(status.Snapshots) != 1 || status.Snapshots[0].Index != 1 || status.Snapshots[0].ID != ids[3] {
		t.Fatalf("unexpected visible snapshots %v", status.Snapshots)
	}
	checkFile(t, s.home, "b", "unselected\n")
	save(t, s.home, "b", "before\n")
	s.json(t, "sync", "--apply").expect(t, false, "")
	save(t, s.home, "b", "unselected\n")
	save(t, s.src, "a", "later\n")
	s.json(t, "sync", "--dry-run", "a").expect(t, true, "")
	save(t, s.home, setting, "0")
	s.json(t, "sync", "--apply", "a").expect(t, false, "snapshot-retention")
	checkFile(t, s.home, "a", "value 5\n")
	save(t, s.home, setting, "1")
	save(t, s.src, "z", "ordinary\n")
	if err := os.Mkdir(filepath.Join(s.home, "z"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.json(t, "sync", "--apply", "a").expect(t, false, "unsupported destination entry")
	if err := os.Remove(filepath.Join(s.src, "z")); err != nil {
		t.Fatal(err)
	}
	if got := snapshotIDs(t, s); !slices.Equal(got, ids) {
		t.Fatalf("premature pruning: %v", got)
	}

	save(t, s.home, setting, "4")
	s.previewRestore(t, ids[0], action)
	s.json(t, "restore", "--apply", "--force", ids[0]).expect(t, true, "")
	checkFile(t, s.home, "a", "value 1\n")
	checkFile(t, s.src, "a", "value 2\n")
	save(t, s.home, setting, "1")
	s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	if got := snapshotIDs(t, s); len(got) != 1 || slices.Contains(ids, got[0]) {
		t.Fatalf("expected only the new snapshot, got %v", got)
	}
	checkFile(t, s.home, "b", "unselected\n")
	checkFile(t, s.src, "b", "before\n")
}

func TestSnapshotRetentionOnRecovery(t *testing.T) {
	s := newSandbox(t, buildCLI(t))
	save(t, s.home, ".chezmoi-sync/snapshot-retention", "1")
	save(t, s.src, "a", "first\n")
	s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	save(t, s.src, "b", "next\n")
	s.probe(t, "fail-state").json(t, "sync", "--apply", "b").expect(t, true, "chezmoi state")
	ids := snapshotIDs(t, s)
	if len(ids) != 2 {
		t.Fatalf("interruption displaced history: %v", ids)
	}
	s.json(t, "restore", ids[1]).expect(t, true, "")
	s.json(t, "recover", "--apply", "b").expect(t, true, "")
	if got := snapshotIDs(t, s); !slices.Equal(got, ids[1:]) {
		t.Fatalf("expected recovered snapshot only, got %v", got)
	}
	checkFile(t, s.home, "a", "first\n")
}
