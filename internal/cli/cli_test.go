package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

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
