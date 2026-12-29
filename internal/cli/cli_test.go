package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestHelp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"--help"}, {"-h"}, {"help"}} {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr)
		if code != 0 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "chezmoi-sync status") {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestCommandHelp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, command := range []string{"status", "update", "sync", "restore", "recover"} {
		t.Run(command, func(t *testing.T) {
			var first string
			for _, args := range [][]string{{"help", command}, {command, "--help"}, {command, "-h"}, {command, "--json", "--help"}} {
				var stdout, stderr bytes.Buffer
				code := Run(args, &stdout, &stderr)
				if code != 0 || stderr.Len() != 0 || !strings.HasPrefix(stdout.String(), "chezmoi-sync "+command+" ") {
					t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
				}
				if first != "" && first != stdout.String() {
					t.Fatalf("different help for %v", args)
				}
				first = stdout.String()
			}
		})
	}
}

func TestInvalidArguments(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"help", "unknown"}, 2},
		{[]string{"help", "sync", "file"}, 2},
		{[]string{"unknown", "--help"}, 2},
		{[]string{"sync", "--unknown"}, 2},
		{[]string{"sync", "--apply", "--dry-run"}, 1},
		{[]string{"status", "--apply"}, 1},
		{[]string{"status", "--dry-run"}, 1},
		{[]string{"update", "--apply"}, 1},
		{[]string{"update", "--dry-run"}, 1},
		{[]string{"update", "file"}, 1},
		{[]string{"restore"}, 1},
		{[]string{"restore", "--force", "1"}, 1},
		{[]string{"restore", "--apply", "--dry-run", "1"}, 1},
		{[]string{"restore", "1", "2"}, 1},
		{[]string{"sync", "--force"}, 2},
		{[]string{"recover"}, 1},
		{[]string{"recover", "--apply", "a", "b"}, 1},
		{[]string{"recover", "--dry-run", "a"}, 1},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tc.args, &stdout, &stderr)
			if code != tc.code || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
			if tc.args[0] == "help" && !strings.Contains(stderr.String(), "recover") {
				t.Error("help usage omits recover")
			}
			if tc.code == 1 && !strings.Contains(stderr.String(), "invalid command or flags") {
				t.Fatalf("expected request rejection before tool lookup, got %q", stderr.String())
			}
		})
	}
}

func TestJSONError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := Run([]string{"unknown", "--json"}, &stdout, &stderr)
	var result struct{ Error string }
	if code != 1 || stderr.Len() != 0 || json.Unmarshal(stdout.Bytes(), &result) != nil ||
		!strings.Contains(result.Error, "invalid command") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestPrintReport(t *testing.T) {
	change := syncer.Change{Path: "my file", Status: " M", Action: "apply", Reason: "source changed"}
	for _, tc := range []struct {
		name    string
		report  syncer.Report
		want    []string
		exclude string
	}{
		{"restore preview", syncer.Report{RestoreID: "snap-id", Restore: []syncer.RestoreAction{{Path: "config", Home: "replace", Source: "create", Baseline: "delete", LaterEdit: true}}, LaterEdits: []string{"config"}}, []string{"home=replace", "source=create", "baseline=delete", "later edit", "restore --apply --force snap-id"}, "No pending"},
		{"restored", syncer.Report{RestoreID: "snap-id", RestoreApplied: true, Restored: []string{"config"}}, []string{"restored: config", "Restore verified"}, "To confirm"},
		{"snapshots", syncer.Report{Snapshots: []syncer.SnapshotInfo{{ID: "snap-id", Index: 1, Entries: 3}}}, []string{"snapshot 1 snap-id", "3 entries"}, "restore --apply"},
		{"clean", syncer.Report{}, []string{"No pending"}, "verified:"},
		{"preview", syncer.Report{
			Checked: true, Changes: []syncer.Change{change},
		}, []string{"my file", "apply", "Checks passed", "--apply"}, "verified:"},
		{"pending review", syncer.Report{
			Changes: []syncer.Change{{Action: "review", Path: "conflict"}},
		}, []string{"review", "conflict"}, "Checks passed"},
		{"partial failure", syncer.Report{
			Checked: true, Changes: []syncer.Change{change}, Applied: []string{"first"},
			Unverified: []string{"my file"}, Error: "verify failed",
		}, []string{"verified: first", "written, recheck: my file"}, "verified: my file"},
		{"blocked", syncer.Report{Error: "no upstream"}, nil, "No pending"},
		{"interrupted", syncer.Report{Recovery: []syncer.Recovery{{
			Path: "sub/a", Action: "apply", Stage: "stage", Parents: []string{"sub"}, Earlier: []string{"e"}, Later: []string{"l"},
		}}, Checked: true}, []string{"recover --apply", "unfinished apply: sub/a", "stage", "check parent directory: sub", "earlier write: e", "later in original plan: l"}, "No pending"},
		{"recovered", syncer.Report{Recovered: []string{"a"}, Checked: true}, []string{"recovered: a"}, "No pending"},
		{"stopped", syncer.Report{Failed: []string{"a"}, Skipped: []string{"b"}, Remaining: []string{"z"}, Error: "interrupted"}, []string{"write failed: a", "not attempted: b", "changed after sync: z"}, "No pending"},
		{"git", syncer.Report{
			Git: &syncer.Repository{Upstream: true, Ahead: 1, Behind: 2, Dirty: true},
		}, []string{"cached", "upstream=true", "ahead=1", "behind=2", "dirty=true", "conflicted=false"}, "Checks passed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			printReport(&out, &diag, tc.report, reportOptions{verbose: true})
			for _, fragment := range tc.want {
				if !strings.Contains(out.String(), fragment) {
					t.Errorf("missing %q in %q", fragment, out.String())
				}
			}
			if strings.Contains(out.String(), tc.exclude) {
				t.Errorf("unexpected %q in %q", tc.exclude, out.String())
			}
			if msg := tc.report.Error; msg == "" {
				if diag.Len() != 0 {
					t.Errorf("unexpected diagnostic %q", diag.String())
				}
			} else if !strings.Contains(diag.String(), msg) || strings.Contains(out.String(), msg) {
				t.Errorf("error must go only to stderr, got %q / %q", out.String(), diag.String())
			}
		})
	}
}
