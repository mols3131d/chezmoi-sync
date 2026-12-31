package e2e

import (
	"path/filepath"
	"testing"
)

func TestSyncPolicies(t *testing.T) {
	bin := buildCLI(t)
	t.Run("removal rules require explicit selection", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.home, "foo", "keep\n")
		save(t, s.src, "a", "first\n")
		save(t, s.src, ".chezmoiremove", `{{ if ne .chezmoi.command "managed" }}foo{{ end }}`)
		s.json(t, "status").expect(t, false, "select paths explicitly")
		s.json(t, "sync", "--apply").expect(t, false, "select paths explicitly")
		wantMissing(t, s.home, "a")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		checkFile(t, s.home, "a", "first\n")
		checkFile(t, s.home, "foo", "keep\n")
	})
	t.Run("command dependent mapping", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "b", "second\n")
		save(t, s.src, ".chezmoiignore", "{{ if eq .chezmoi.command \"source-path\" }}b{{ end }}\n")
		s.json(t, "sync", "--dry-run", "a", "b").expect(t, true, "")
		result := s.json(t, "sync", "--apply", "a", "b")
		checkFile(t, s.home, "a", "first\n")
		wantMissing(t, s.home, "b")
		result.expect(t, true, "source-path", "a")
	})
	t.Run("templated ignore requires explicit selection", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "modify_z", "#!/bin/sh\necho ran >> \"$HOME/observed\"\ncat\n")
		save(t, s.src, ".chezmoiignore", "{{ if eq .chezmoi.command \"managed\" }}z{{ end }}\n")
		s.json(t, "sync", "--apply").expect(t, false, "templated ignore")
		wantMissing(t, s.home, "a")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		wantMissing(t, s.home, "observed")
	})
	t.Run("external directory blocks discovery", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "dot_config/external_pkg/sub/file", "external\n")
		save(t, s.src, "chosen", "safe\n")
		s.json(t, "status").expect(t, false, "external directory")
		s.json(t, "sync", "--apply", "chosen").expect(t, false, "external directory")
		wantMissing(t, s.home, "chosen")
		wantMissing(t, s.home, filepath.Join(".config", "pkg"))
	})
	t.Run("native static ignore", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, ".chezmoiignore", "cache/\n")
		save(t, s.src, "cache/modify_child", "must never run\n")
		save(t, s.src, ".chezmoiexternal.toml.bak", "{{ invalid }}")
		save(t, s.src, "chosen", "safe\n")
		s.mustStatus(t).plan(t, "apply chosen")
		s.json(t, "sync", "--apply").expect(t, true, "", "chosen")
		checkFile(t, s.home, "chosen", "safe\n")
		wantMissing(t, s.home, "cache")
	})
}
