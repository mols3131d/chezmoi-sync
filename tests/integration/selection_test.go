package integration

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
	"github.com/mols3131d/chezmoi-sync/internal/syncer"
)

func TestManagedSelection(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_config/example")
	put(t, filepath.Join(f.src, ".chezmoiignore"), "ignored\n")
	put(t, filepath.Join(f.src, "ignored"), "ignored")
	if _, err := f.Run(syncer.Request{Command: "status", Paths: []string{".config/example"}}); err != nil {
		t.Fatalf("expected managed file selection to succeed: %v", err)
	}
	for _, name := range []string{".config", "ignored", "missing"} {
		req := syncer.Request{Command: "status", Paths: []string{".config/example", name}}
		if _, err := f.Run(req); !errors.Is(err, chezmoi.ErrUnmanaged) || !strings.HasSuffix(err.Error(), fmt.Sprintf(": %q", name)) {
			t.Errorf("expected path rejection for %q, got %v", name, err)
		}
	}
}

func TestDeferredEntries(t *testing.T) {
	f := setup(t)
	put(t, filepath.Join(f.src, "modify_other"), "#!/bin/sh\necho hit > \"$HOME/probe\"\ncat\n")
	put(t, filepath.Join(f.src, "encrypted_secret"), "not encrypted")
	// With no safe targets, do not fall back to an unqualified native status.
	for _, paths := range [][]string{nil, {"other"}, {"secret"}} {
		result, err := f.Run(syncer.Request{Command: "status", Paths: paths})
		if err != nil {
			t.Fatalf("status %v: %v", paths, err)
		}
		want := paths
		if paths == nil {
			want = []string{"other", "secret"}
		}
		if len(result.Changes) != len(want) {
			t.Fatalf("expected %v, got %v", want, result.Changes)
		}
		for i, item := range result.Changes {
			if item.Path != want[i] || item.Action != "review" || item.Status != "??" {
				t.Fatalf("expected unevaluated entry, got %+v", item)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(f.dest, "probe")); !os.IsNotExist(err) {
		t.Fatalf("modify script was not isolated: %v", err)
	}
}

func TestRejectExternalManifestsBeforeDiscovery(t *testing.T) {
	f := setup(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	put(t, filepath.Join(f.src, "chosen"), "safe")
	for _, tc := range []struct{ name, kind string }{
		{".chezmoiexternal.toml", "archive"},
		{".chezmoiexternal.yaml", "file"},
		{".chezmoiexternal.toml.tmpl", "archive-file"},
		{".chezmoiexternals/team.toml", "archive"},
	} {
		path := filepath.Join(f.src, "sub", tc.name)
		contents := fmt.Sprintf("[other]\ntype='%s'\nurl='%s'\n", tc.kind, server.URL)
		if tc.kind == "file" {
			contents = fmt.Sprintf("other:\n  type: file\n  url: %q\n", server.URL)
		}
		put(t, path, contents)
		_, err := f.Run(syncer.Request{Command: "status", Paths: []string{"chosen"}})
		if err == nil || !strings.Contains(err.Error(), "external manifest") {
			t.Errorf("expected external manifest rejection for %s (%q), got %v", tc.name, tc.kind, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(f.src, ".chezmoiignore"), "sub/\n")
	put(t, filepath.Join(f.src, "sub", ".chezmoiexternal.toml"),
		fmt.Sprintf("[other]\ntype='archive'\nurl='%s'\n", server.URL))
	if _, err := f.Run(syncer.Request{Command: "status", Paths: []string{"chosen"}}); err == nil || !strings.Contains(err.Error(), "external manifest") {
		t.Fatalf("expected the same policy for ignored externals: %v", err)
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("unexpected external requests: %d", n)
	}
}

func TestIncompleteCreateInventory(t *testing.T) {
	f := setup(t)
	put(t, filepath.Join(f.src, ".chezmoiignore"), "ignored\n")
	put(t, filepath.Join(f.src, "create_ignored"), "ignored")
	put(t, filepath.Join(f.src, "a"), "safe")
	put(t, filepath.Join(f.src, "create_b"), "blocked")
	put(t, filepath.Join(f.src, "z"), "after the blocked file")
	if err := os.Mkdir(filepath.Join(f.dest, "b"), 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := f.Run(syncer.Request{Command: "status"})
	if err == nil || !strings.Contains(err.Error(), "incomplete managed list") {
		t.Fatalf("incomplete listing must fail: %v", err)
	}
	result, err := f.Run(syncer.Request{Command: "sync", Apply: true, Paths: []string{"a"}})
	if err != nil || len(result.Applied) != 1 || result.Applied[0] != "a" {
		t.Fatalf("explicit file should still be applied: %+v, %v", result, err)
	}
	expect(t, filepath.Join(f.dest, "a"), "safe")
	if _, err := os.Stat(filepath.Join(f.dest, "z")); !os.IsNotExist(err) {
		t.Fatalf("unselected file was changed: %v", err)
	}
}

func TestIgnoredCreateInventory(t *testing.T) {
	f := setup(t)
	put(t, filepath.Join(f.src, ".chezmoiignore"), "ignored\n.config/\n")
	put(t, filepath.Join(f.src, "create_ignored"), "ignored")
	put(t, filepath.Join(f.src, "dot_config", "create_other.tmpl"), "ignored")
	put(t, filepath.Join(f.src, "chosen"), "safe")

	status, err := f.Run(syncer.Request{Command: "status"})
	if err != nil || len(status.Changes) != 1 || status.Changes[0].Path != "chosen" {
		t.Fatalf("expected only chosen in status: %+v, %v", status, err)
	}
	result, err := f.Run(syncer.Request{Command: "sync", Apply: true})
	if err != nil || len(result.Applied) != 1 || result.Applied[0] != "chosen" {
		t.Fatalf("expected only chosen to be applied: %+v, %v", result, err)
	}
	expect(t, filepath.Join(f.dest, "chosen"), "safe")
	for _, path := range []string{"ignored", ".config"} {
		if _, err := os.Stat(filepath.Join(f.dest, path)); !os.IsNotExist(err) {
			t.Errorf("ignored path %q was not left absent: %v", path, err)
		}
	}
}
