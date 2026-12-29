package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestCommandErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, args := range []string{
		"--json unknown",
		"--json -v -p absolute status file --apply",
		"snapshot -n restore 1 --apply --json",
		"status file --json --apply",
		"update path --json",
		"recover a --json b",
		"sync --apply a --dry-run --json",
		"snapshot list --apply --json",
		"snapshot list path --json",
		"snapshot restore --json",
		"snapshot restore 1 --json --force",
		"restore --json 1 2",
		"snapshot restore --json -- 1 --apply",
	} {
		t.Run(args, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := Run(strings.Fields(args), &out, &diag)
			var r syncer.Report
			if code != 1 || diag.Len() != 0 || json.Unmarshal(out.Bytes(), &r) != nil || !strings.Contains(r.Error, "invalid command or flags") {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
			}
		})
	}
	for _, args := range []string{
		"-test.conf sync --apply --json",
		"-vtest.conf sync --apply --json",
		"sync -test.conf file --apply --json",
		"sync file -vvtest.conf --apply --json",
		"sync file --json -nvtest.run=ignored",
		"snapshot -test.conf restore 1 --apply",
		"sync file --json --force",
		"snapshot restore 1 --json --apply=bad",
		"snapshot list --json --unknown",
		"snapshot invalid",
		"completion invalid",
		"completion bash extra",
		"help snapshot restore 1",
		"--apply=true sync",
		"--force restore 1 --apply",
		"snapshot -- x restore 1 --apply",
		"snapshot --force=true restore 1 --apply",
		"-p invalid sync --apply",
		"sync file --json --path-style=other",
		"sync file -path-style=absolute --apply",
		"sync -json --apply",
		"restore 1 -force --apply",
		"sync --json -help --apply",
		"snapshot --apply=true restore 1",
	} {
		t.Run(args, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := Run(strings.Fields(args), &out, &diag)
			if code != 2 || out.Len() != 0 || diag.Len() == 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), diag.String())
			}
		})
	}
}

func TestSnapshotHelp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, verb := range []string{"list", "restore"} {
		var out, diag bytes.Buffer
		for _, args := range [][]string{{"help", "snapshot", verb}, {"snapshot", verb, "--json", "-h"}} {
			out.Reset()
			if code := Run(args, &out, &diag); code != 0 || diag.Len() != 0 || !strings.HasPrefix(out.String(), "chezmoi-sync snapshot "+verb+" ") {
				t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), diag.String())
			}
		}
	}
}

func TestCompletion(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := Run([]string{"completion", shell}, &out, &diag)
			if code != 0 || diag.Len() != 0 || !strings.Contains(out.String(), "chezmoi-sync") || !strings.Contains(out.String(), "__complete") {
				t.Fatalf("exit %d, output length %d, stderr %q", code, out.Len(), diag.String())
			}
		})
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"snapshot", ""}, "restore"},
		{[]string{"sync", "-test.conf"}, ":4"},
		{[]string{"snapshot", "restore", "1", "--f"}, "--force"},
		{[]string{"sync", "file", "--a"}, "--apply"},
		{[]string{"status", "--path-style", "a"}, "absolute"},
	} {
		var out, diag bytes.Buffer
		code := Run(append([]string{"__complete"}, tc.args...), &out, &diag)
		if code != 0 || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", tc.args, code, out.String(), diag.String())
		}
	}
}

func TestCommonHelp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, args := range []string{"-h -- sync --apply", "--help", "-v -h sync", "-p absolute snapshot restore -h", "sync file -h"} {
		var out, diag bytes.Buffer
		if code := Run(strings.Fields(args), &out, &diag); code != 0 || diag.Len() != 0 {
			t.Fatalf("%s: exit %d stderr %q", args, code, diag.String())
		}
		for _, flag := range []string{"-v, --verbose", "-p, --path-style", "-n, --dry-run", "-h, --help"} {
			if !strings.Contains(out.String(), flag) {
				t.Errorf("%s: missing %q", args, flag)
			}
		}
	}
}

func TestReportWarningsAndDisplayPaths(t *testing.T) {
	root := t.TempDir()
	opts := reportOptions{command: "status", destDir: root}
	r := syncer.Report{
		Git:         &syncer.Repository{Behind: 1, Conflicted: true},
		Snapshots:   []syncer.SnapshotInfo{{ID: "prior", Status: "complete"}, {ID: "unsafe", Status: "in_progress"}},
		Changes:     []syncer.Change{{Status: "??", Path: "file", Action: "review", Reason: "unfinished sync; inspect with recover"}},
		Recovery:    []syncer.Recovery{{Action: "re-add", Path: "file", Stage: "saved", Earlier: []string{"earlier"}, Later: []string{"later"}, Parents: []string{"parent"}}},
		Interrupted: "unfinished restore", Applied: []string{"ok"}, Unverified: []string{"uncertain"}, Failed: []string{"failed"}, Skipped: []string{"skipped"}, Remaining: []string{"remaining"}, Error: "review required",
	}
	var out, diag bytes.Buffer
	printReport(&out, &diag, r, opts)
	for _, want := range []string{
		"behind=1", "conflicted=true", "unsafe", "unfinished restore",
		"?? " + filepath.Join(root, "file"),
		"inspect with recover", "original checkout",
		"written, recheck: " + filepath.Join(root, "uncertain"),
		"verified: " + filepath.Join(root, "ok"),
		"write failed: " + filepath.Join(root, "failed"),
		"not attempted: " + filepath.Join(root, "skipped"),
		"changed after sync: " + filepath.Join(root, "remaining"),
		filepath.Join(root, "parent"),
		filepath.Join(root, "earlier"),
		filepath.Join(root, "later"),
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
	if strings.Contains(out.String(), "prior") || strings.Contains(out.String(), filepath.Join(root, "saved")) || diag.String() != "chezmoi-sync: review required\n" {
		t.Fatalf("unexpected streams %q %q", out.String(), diag.String())
	}
}

func TestSnapshotDisplayPaths(t *testing.T) {
	root := t.TempDir()
	myFile := filepath.Join(root, "my file")
	opts := reportOptions{command: "snapshot list", destDir: root}
	r := syncer.Report{Snapshots: []syncer.SnapshotInfo{{Index: 4, ID: "older", Status: "complete", Paths: []string{"my file"}}}}
	var out, diag bytes.Buffer
	r.Recovery = []syncer.Recovery{{Path: "pending", Action: "apply", Stage: "saved"}}
	printReport(&out, &diag, r, opts)
	if !strings.Contains(out.String(), "unfinished apply: "+filepath.Join(root, "pending")) {
		t.Fatal(out.String())
	}
	if !strings.Contains(out.String(), "4 older") || !strings.Contains(out.String(), myFile) || strings.Contains(out.String(), "No pending") {
		t.Fatal(out.String())
	}
	out.Reset()
	r.Recovery = nil
	opts.command = "restore"
	r.RestoreID = "older"
	r.Restore = []syncer.RestoreAction{{Path: "my file", LaterEdit: true}}
	r.Restored = []string{"done"}
	r.LaterEdits = []string{"my file"}
	printReport(&out, &diag, r, opts)
	if !strings.Contains(out.String(), myFile) || !strings.Contains(out.String(), "restored: "+filepath.Join(root, "done")) || !strings.Contains(out.String(), "--force older") {
		t.Fatal(out.String())
	}
}
