package syncer

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSelection(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	for _, path := range []string{"dir/file", "~/dir/file", filepath.Join(home, "dir", "file")} {
		got, err := selection(home, []string{path})
		if err != nil || len(got) != 1 || !got["dir/file"] {
			t.Errorf("selection(%q) = %v, %v; want only dir/file", path, got, err)
		}
	}

	for _, tc := range []struct{ path, rejected string }{
		{"../outside", "../outside"},
		{".", "."},
		{"", ""},
		{filepath.Join(root, "outside"), filepath.Join("..", "outside")},
	} {
		for _, paths := range [][]string{{tc.path}, {"pending", tc.path}, {tc.path, "pending"}} {
			got, err := selection(home, paths)
			if len(got) != 0 || err == nil || !strings.Contains(err.Error(), strconv.Quote(tc.rejected)) {
				t.Errorf("selection(%q) = %v, %v; want rejection of %q and no selected files", paths, got, err, tc.rejected)
			}
		}
	}
}

func TestManagedSelection(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_config/example")
	put(t, filepath.Join(f.src, ".chezmoiignore"), ".betterleaks*.toml\nignored\n")
	put(t, filepath.Join(f.src, "ignored"), "ignored")
	for _, name := range []string{".config", "ignored", "missing"} {
		req := Request{Command: "status", Paths: []string{".config/example", name}}
		if _, err := f.Run(req); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("expected path rejection for %q, got %v", name, err)
		}
	}
}

func TestDeferredEntries(t *testing.T) {
	f := setup(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	put(t, filepath.Join(f.src, ".chezmoiexternals", "files.toml"), fmt.Sprintf("[remote]\ntype='file'\nurl='%s'\n", server.URL))
	put(t, filepath.Join(f.src, "modify_other"), "#!/bin/sh\necho hit > \"$HOME/probe\"\ncat\n")
	put(t, filepath.Join(f.src, "encrypted_secret"), "not encrypted")
	// With no safe targets, an unqualified status would evaluate all three.
	for _, paths := range [][]string{nil, {"other"}, {"remote", "secret"}} {
		result, err := f.Run(Request{Command: "status", Paths: paths})
		if err != nil {
			t.Fatalf("status %v: %v", paths, err)
		}
		want := paths
		if paths == nil {
			want = []string{"other", "remote", "secret"}
		}
		if len(result.Changes) != len(want) {
			t.Fatalf("expected %v, got %v", want, result.Changes)
		}
		for i, item := range result.Changes {
			if item.Path != want[i] || item.Action != review || item.Status != "??" {
				t.Fatalf("expected unevaluated entry, got %+v", item)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(f.dest, "probe")); !os.IsNotExist(err) {
		t.Fatalf("modify script was not isolated: %v", err)
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("unexpected external requests: %d", n)
	}
}

func TestRejectEagerExternalsBeforeDiscovery(t *testing.T) {
	f := setup(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	put(t, filepath.Join(f.src, "chosen"), "safe")
	for _, tc := range []struct{ name, kind string }{
		{".chezmoiexternal.toml", "archive"},
		{".chezmoiexternal.toml.tmpl", "archive-file"},
		{".chezmoiexternal.toml", "{{ .chezmoi.command }}"},
		{".chezmoiexternals/team.toml", "archive"},
		{".chezmoiexternals/team.toml.tmpl", "{{ .chezmoi.command }}"},
	} {
		path := filepath.Join(f.src, "sub", tc.name)
		put(t, path, fmt.Sprintf("[other]\ntype='%s'\nurl='%s'\n", tc.kind, server.URL))
		_, err := f.Run(Request{Command: "status", Paths: []string{"chosen"}})
		if err == nil || !strings.Contains(err.Error(), "external manifest") {
			t.Errorf("expected external manifest rejection for %s (%q), got %v", tc.name, tc.kind, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("unexpected attempts to download an external archive: %d", n)
	}
}

func TestExternalDirectoryExceptions(t *testing.T) {
	f := setup(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	put(t, filepath.Join(f.src, "chosen"), "safe")
	put(t, filepath.Join(f.src, "private_dot_cache", ".chezmoiexternal.toml"),
		fmt.Sprintf("[other]\ntype='archive'\nurl='%s'\n", server.URL))
	request := Request{Command: "status", Paths: []string{"chosen"}}
	rules := filepath.Join(f.src, ".chezmoiignore")
	put(t, rules, ".betterleaks*.toml\n.cache/\n")
	if result, err := f.Run(request); err != nil || len(result.Changes) != 1 {
		t.Fatalf("ignored archive affected selection: %+v, %v", result, err)
	}
	for _, pattern := range []string{".cache/\n!.cache/", "!.cache/\n.cache/", "{{ if false }}.cache/{{ end }}"} {
		put(t, rules, ".betterleaks*.toml\n"+pattern+"\n")
		if _, err := f.Run(request); err == nil || !strings.Contains(err.Error(), "external manifest") {
			t.Fatalf("active archive for %q escaped preflight: %v", pattern, err)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Fatalf("unexpected requests: %d", n)
	}
}
