package cli

import (
	"bytes"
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
	for _, command := range []string{"status", "sync"} {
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

func TestCommonHelp(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, args := range []string{"-h -- sync --apply", "--help", "-v -h sync", "-p absolute sync -h", "sync file -h"} {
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
