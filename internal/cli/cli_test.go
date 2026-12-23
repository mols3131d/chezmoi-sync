package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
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
	for _, command := range []string{"status", "update", "sync"} {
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
		{[]string{"update", "file"}, 1},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(tc.args, &stdout, &stderr)
			if code != tc.code || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}

func TestJSONError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"unknown", "--json"}, &stdout, &stderr)
	var result struct{ Error string }
	if code != 1 || stderr.Len() != 0 || json.Unmarshal(stdout.Bytes(), &result) != nil || result.Error == "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}
