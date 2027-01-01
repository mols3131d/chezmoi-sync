package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSyncContracts(t *testing.T) {
	bin := buildCLI(t)
	t.Run("C5 status accepts unchanged paths", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "clean", "pending")
		save(t, s.src, "pending", "after\n")
		for _, paths := range [][]string{{"clean"}, {"clean", "pending"}, {"pending", "clean"}} {
			t.Run(strings.Join(paths, "+"), func(t *testing.T) {
				r := s.mustStatus(t, paths...)
				if len(paths) == 1 {
					r.plan(t)
				} else {
					r.plan(t, "apply pending")
				}
			})
		}
	})
	t.Run("capture under exact directory leaves siblings untouched", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "exact_cfg/a", "exact_cfg/b", "ordinary")
		save(t, s.home, "cfg/a", "selected\n")
		save(t, s.home, "cfg/b", "home conflict\n")
		save(t, s.src, "exact_cfg/b", "source conflict\n")
		save(t, s.home, "cfg/new", "local only\n")
		save(t, s.home, "ordinary", "capture\n")

		result := s.json(t, "sync", "--apply")
		result.expect(t, true, "", "ordinary")
		result.plan(t, "review cfg/a", "review cfg/b", "review cfg/new", "re-add ordinary")
		checkFile(t, s.src, "exact_cfg/a", "before\n")
		checkFile(t, s.src, "exact_cfg/b", "source conflict\n")
		checkFile(t, s.home, "cfg/b", "home conflict\n")
		checkFile(t, s.home, "cfg/new", "local only\n")
		wantMissing(t, s.src, "exact_cfg/new")
		checkFile(t, s.src, "ordinary", "capture\n")
	})
	t.Run("apply only the selected file and its missing parents", func(t *testing.T) {
		s := newSandbox(t, bin)
		s.baseline(t, "exact_cfg/old")
		save(t, s.home, "cfg/keep", "unmanaged\n")
		save(t, s.src, "exact_cfg/new/selected", "new\n")
		save(t, s.src, "exact_cfg/new/other", "not selected\n")

		result := s.json(t, "sync", "--apply", "cfg/new/selected")
		result.expect(t, true, "", "cfg/new/selected")
		checkFile(t, s.home, "cfg/new/selected", "new\n")
		checkFile(t, s.home, "cfg/keep", "unmanaged\n")
		wantMissing(t, s.home, "cfg/new/other")
	})
}

func TestSourceSubdirectory(t *testing.T) {
	bin := buildCLI(t)
	for _, kind := range []string{"file", "archive"} {
		t.Run(kind, func(t *testing.T) {
			s := newSandbox(t, bin)
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				requests.Add(1)
			}))
			defer server.Close()
			save(t, s.src, ".chezmoiroot", ".src\n")
			save(t, s.src, ".src/chosen", "pending")
			save(t, s.src, ".src/.chezmoiexternal.toml", fmt.Sprintf("[other]\ntype='%s'\nurl='%s/archive.tar.gz'\n", kind, server.URL))
			r := s.json(t, "status", "chosen")
			if requests.Load() != 0 {
				t.Error("discovery downloaded an unrelated external")
			}
			r.expect(t, false, "external manifest")
		})
	}
}
