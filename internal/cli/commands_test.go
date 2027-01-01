package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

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
		{[]string{"sync", "--force"}, 2},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tc.args, &stdout, &stderr)
			if code != tc.code || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
			if tc.code == 1 && !strings.Contains(stderr.String(), "invalid command or flags") {
				t.Fatalf("expected request rejection before tool lookup, got %q", stderr.String())
			}
		})
	}
}

func TestCommandErrors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, args := range []string{
		"--json unknown",
		"--json -v -p absolute status file --apply",
		"status file --json --apply",
		"sync --apply a --dry-run --json",
	} {
		t.Run(args, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := Run(strings.Fields(args), &out, &diag)
			var r struct{ Error string }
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
		"sync file --json --force",
		"completion invalid",
		"completion bash extra",
		"--apply=true sync",
		"-p invalid sync --apply",
		"sync file --json --path-style=other",
		"sync file -path-style=absolute --apply",
		"sync -json --apply",
		"sync --json -help --apply",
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
		{[]string{"sync", "-test.conf"}, ":4"},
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
