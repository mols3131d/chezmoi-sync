package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"--help"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "chezmoi-sync status") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestInvalidArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
	}{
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
