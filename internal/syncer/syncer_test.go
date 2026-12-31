package syncer

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

func TestRequestValidation(t *testing.T) {
	path := []string{"example"}
	for _, tc := range []struct {
		request Request
		want    bool
	}{
		{Request{Command: "status", Paths: path}, true},
		{Request{Command: "status", Apply: true}, false},
		{Request{Command: "status", DryRun: true}, false},
		{Request{Command: "sync"}, true},
		{Request{Command: "sync", Apply: true, Paths: path}, true},
		{Request{Command: "sync", DryRun: true, Paths: path}, true},
		{Request{Command: "sync", Apply: true, DryRun: true}, false},
		{Request{Command: "unknown"}, false},
	} {
		if tc.request.valid() != tc.want {
			t.Errorf("valid(%+v) should be %t", tc.request, tc.want)
		}
	}
}

func TestReportHidesInternalState(t *testing.T) {
	change := Change{
		Path: "example", Action: capture, Status: "MM", Reason: "home changed",
		Observation: chezmoi.Observation{
			File:       chezmoi.ManagedFile{Absolute: "private-home", SourceAbsolute: "private-source"},
			HomeDigest: "private-local-digest", TargetDigest: "private-target-digest",
		},
	}
	data, err := json.Marshal(Report{Changes: []Change{change}})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("private-")) || !bytes.Contains(data, []byte("example")) {
		t.Fatal("report must expose the relative path and keep diagnostic data private")
	}
}
