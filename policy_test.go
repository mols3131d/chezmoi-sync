package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSyncPolicies(t *testing.T) {
	bin := buildCLI(t)
	for _, kind := range []string{"new", "update", "missing", "public", "dynamic"} {
		t.Run("ignored parent "+kind, func(t *testing.T) {
			if kind == "public" {
				requireUnix(t)
			}
			if kind == "update" {
				requireReplacement(t)
			}
			s := newSandbox(t, bin)
			if err := os.Remove(filepath.Join(s.src, ".chezmoiignore")); err != nil {
				t.Fatal(err)
			}
			const dir = ".config/example"
			const path = dir + "/prefs"
			const source = "dot_config/example/"
			if kind != "missing" {
				if err := os.MkdirAll(filepath.Join(s.home, dir), 0o700); err != nil {
					t.Fatal(err)
				}
				if kind == "public" {
					if err := os.Chmod(filepath.Join(s.home, dir), 0o755); err != nil {
						t.Fatal(err)
					}
				}
			}
			rule := "!prefs\n"
			if kind == "dynamic" {
				rule = "!{{ \"prefs\" }}\n"
			}
			save(t, s.src, source+".chezmoiignore", rule)
			save(t, s.src, source+"local", "ignored\n")
			if kind == "update" {
				s.baseline(t, source+"prefs")
			}
			save(t, s.src, source+"prefs", "after\n")
			if kind == "missing" {
				s.json(t, "status").plan(t, "review "+path)
				s.json(t, "sync", "--apply", path).expect(t, false, "review required")
				wantMissing(t, s.home, dir)
				return
			}
			s.json(t, "status").plan(t, "apply "+path)
			if kind == "public" || kind == "dynamic" {
				s.json(t, "sync", "--apply", path).expect(t, false, "parent")
				wantMissing(t, s.home, path)
				return
			}
			s.json(t, "sync", "--dry-run", path).expect(t, true, "")
			args := []string{"sync", "--apply"}
			if kind == "new" {
				args = append(args, path)
			}
			s.json(t, args...).expect(t, true, "", path)
			checkFile(t, s.home, path, "after\n")
			wantMissing(t, s.home, dir+"/local")
			if runtime.GOOS != "windows" && mode(t, filepath.Join(s.home, dir)) != 0o700 {
				t.Fatal("changed permissions on the excluded parent")
			}
		})
	}
	for _, scope := range []string{"full", "selected"} {
		t.Run("verify renders old "+scope, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "a.tmpl", `{{ if and (ne .chezmoi.command "verify") (stat (joinPath .chezmoi.homeDir "b")) }}new{{ else }}old{{ end }}`)
			save(t, s.src, "b", "created")
			args := []string{"sync", "--apply"}
			if scope == "selected" {
				args = append(args, "a", "b")
			}
			r := s.json(t, args...)
			r.expect(t, true, "final verification failed", "b")
			if !slices.Equal(r.Unverified, []string{"a"}) || len(r.Remaining)+len(r.Recovery) != 0 {
				t.Fatalf("incorrect verification result: %+v", r)
			}
			checkFile(t, s.home, "a", "old")
			s.json(t, "status").plan(t, "apply a")
		})
	}
	t.Run("command dependent removal", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.home, "foo", "keep\n")
		save(t, s.src, "a", "first\n")
		save(t, s.src, ".chezmoiremove", `{{ if ne .chezmoi.command "managed" }}foo{{ end }}`)
		plan := s.json(t, "status")
		result := s.json(t, "sync", "--apply")
		wantMissing(t, s.home, "a")
		plan.plan(t, "apply a", "review foo")
		result.expect(t, false, "review required")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		checkFile(t, s.home, "foo", "keep\n")
		s.json(t, "status").plan(t, "review foo")
	})
	t.Run("argument dependent remaining", func(t *testing.T) {
		s := newSandbox(t, bin)
		// Match the target name without depending on OS path separators.
		save(t, s.src, "z.tmpl", `{{ if and (stat (joinPath .chezmoi.homeDir "a")) (not (hasSuffix "z" (last .chezmoi.args))) }}new{{ else }}old{{ end }}`)
		s.tool(t, "chezmoi", "apply")
		save(t, s.src, "a", "first\n")
		result := s.json(t, "sync", "--apply")
		result.expect(t, true, "remaining", "a")
		if !slices.Equal(result.Remaining, []string{"z"}) {
			t.Fatalf("missing follow-up %v", result.Remaining)
		}
		checkFile(t, s.home, "z", "old")
		s.json(t, "status").plan(t, "review z")
		s.json(t, "status", "z").plan(t)
	})
	t.Run("error after grouped status", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "aa.tmpl", `{{ if stat (joinPath .chezmoi.homeDir "b") }}new{{ else }}old{{ end }}`)
		s.tool(t, "chezmoi", "apply")
		save(t, s.src, "a.tmpl", `{{ if and (stat (joinPath .chezmoi.homeDir "b")) (eq .chezmoi.command "status") (hasSuffix "b" (last .chezmoi.args)) }}changed{{ else }}old{{ end }}`)
		save(t, s.src, "b.tmpl", `{{ if and (stat (joinPath .chezmoi.homeDir "b")) (eq .chezmoi.command "status") (eq (last .chezmoi.args) "--") }}{{ .missing }}{{ else }}valid{{ end }}`)
		result := s.json(t, "sync", "--apply")
		result.expect(t, true, "refresh after sync")
		if !slices.Equal(result.Unverified, []string{"a", "b"}) || !slices.Equal(result.Remaining, []string{"aa"}) {
			t.Fatalf("published an incomplete verification: %+v", result)
		}
		checkFile(t, s.home, "a", "old")
		checkFile(t, s.home, "b", "valid")
		s.json(t, "status", "a", "b").plan(t, "review a")
	})
	t.Run("selected batch invalidates a written template", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a.tmpl", `{{ if and (stat (joinPath .chezmoi.homeDir "b")) (eq .chezmoi.command "status") (hasSuffix "b" (last .chezmoi.args)) }}new{{ else }}old{{ end }}`)
		save(t, s.src, "b", "created")
		save(t, s.src, "unrelated.tmpl", `{{ .missing }}`)
		result := s.json(t, "sync", "--apply", "a", "b")
		result.expect(t, true, "final verification failed", "b")
		if !slices.Equal(result.Unverified, []string{"a"}) || len(result.Remaining) != 0 {
			t.Fatalf("missing selected verification result: %+v", result)
		}
		checkFile(t, s.home, "a", "old")
		s.json(t, "status", "a").plan(t)
		s.json(t, "status", "a", "b").plan(t, "review a")
	})
	t.Run("full status invalidates a written template", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a.tmpl", `{{ if and (stat (joinPath .chezmoi.homeDir "b")) (eq .chezmoi.command "status") (eq (last .chezmoi.args) "--") }}new{{ else }}old{{ end }}`)
		save(t, s.src, "b", "created")
		result := s.json(t, "sync", "--apply")
		result.expect(t, true, "final verification failed", "b")
		if !slices.Equal(result.Unverified, []string{"a"}) || len(result.Remaining) != 0 {
			t.Fatalf("duplicate or missing verification result: %+v", result)
		}
		checkFile(t, s.home, "a", "old")
	})
	t.Run("command dependent mapping", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "b", "second\n")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if eq .chezmoi.command \"source-path\" }}b{{ end }}\n")
		preview := s.json(t, "sync", "--dry-run")
		result := s.json(t, "sync", "--apply")
		wantMissing(t, s.home, "a")
		wantMissing(t, s.home, "b")
		preview.expect(t, false, "source-path")
		result.expect(t, false, "source-path")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	})
	t.Run("command dependent ignore", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "z", "last\n")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if eq .chezmoi.command \"managed\" }}z{{ end }}\n")
		plan := s.json(t, "status")
		result := s.json(t, "sync", "--apply")
		wantMissing(t, s.home, "a")
		wantMissing(t, s.home, "z")
		plan.plan(t, "apply a", "review z")
		result.expect(t, false, "review required")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
	})
	t.Run("command dependent remaining", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "z.tmpl", `{{ if stat (joinPath .chezmoi.homeDir "a") }}new{{ else }}old{{ end }}`)
		s.tool(t, "chezmoi", "apply")
		save(t, s.src, "a", "first\n")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n"+`{{ if and (eq .chezmoi.command "managed") (stat (joinPath .chezmoi.homeDir "a")) }}z{{ end }}`)
		result := s.json(t, "sync", "--apply")
		result.expect(t, true, "remaining", "a")
		if !slices.Equal(result.Remaining, []string{"z"}) {
			t.Fatalf("missing follow-up %v", result.Remaining)
		}
		checkFile(t, s.home, "z", "old")
	})
	t.Run("deferred full status", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		save(t, s.src, "modify_x", "#!/bin/sh\necho ran >> \"$HOME/observed\"\ncat\n")
		save(t, s.src, "a", "first\n")
		save(t, s.src, "z.tmpl", `{{ if eq (last .chezmoi.args) "--" }}new{{ else }}old{{ end }}`)
		s.json(t, "status").plan(t, "apply a", "review x", "review z")
		s.json(t, "sync", "--apply").expect(t, false, "review required")
		save(t, s.src, ".chezmoiremove", `{{ if ne .chezmoi.command "managed" }}foo{{ end }}`)
		s.json(t, "sync", "--apply").expect(t, false, "select paths explicitly")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		wantMissing(t, s.home, "observed")
	})
	t.Run("command dependent modifier", func(t *testing.T) {
		requireUnix(t)
		s := newSandbox(t, bin)
		save(t, s.src, "a", "first\n")
		save(t, s.src, "modify_z", "#!/bin/sh\necho ran >> \"$HOME/observed\"\ncat\n")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if eq .chezmoi.command \"managed\" }}z{{ end }}\n")
		s.json(t, "sync", "--apply").expect(t, false, "select paths explicitly")
		s.json(t, "sync", "--apply", "a").expect(t, true, "", "a")
		wantMissing(t, s.home, "observed")
	})
	for _, name := range []string{"external_cache/file", "modify_cache", "cache/modify_child"} {
		t.Run("ignored special "+name, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\ncache\n")
			save(t, s.src, name, "must never run\n")
			save(t, s.src, "chosen.tmpl", `{{ "unchanged" }}`)
			s.tool(t, "chezmoi", "apply")
			save(t, s.src, "plain", "pending\n")
			s.json(t, "status").plan(t, "apply plain")
			s.json(t, "sync", "--apply").expect(t, true, "", "plain")
			s.json(t, "status").plan(t)
		})
	}
	t.Run("sibling ignore", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "chosen", "safe\n")
		save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\nbad/\n")
		save(t, s.src, "bad/.chezmoiexternal.toml", "invalid toml")
		save(t, s.src, "aaa/.chezmoiignore", `{{ if eq .chezmoi.os "linux" }}cache{{ end }}`)
		s.json(t, "status", "chosen").plan(t, "apply chosen")
		s.json(t, "sync", "--apply", "chosen").expect(t, true, "", "chosen")
	})
	for _, direction := range []string{"apply", "re-add"} {
		t.Run("external directory "+direction, func(t *testing.T) {
			s := newSandbox(t, bin)
			const source = "dot_config/external_pkg/sub/file"
			const target = ".config/pkg/sub/file"
			s.baseline(t, source)
			home, repo := "before\n", "before\n"
			if direction == "apply" {
				repo = "upstream\n"
				save(t, s.src, source, repo)
			} else {
				home = "local\n"
				save(t, s.home, target, home)
			}
			s.json(t, "sync", "--apply").expect(t, false, "review required")
			external := s
			external.src = filepath.Join(s.src, "dot_config", "external_pkg")
			external.initGit(t)
			plan := s.json(t, "status", target)
			apply := s.json(t, "sync", "--apply", target)
			checkFile(t, s.src, source, repo)
			checkFile(t, s.home, target, home)
			if external.git(t, "status", "--porcelain") != "" {
				t.Error("changed the nested checkout")
			}
			plan.plan(t, "review "+target)
			apply.expect(t, false, "review required")
			save(t, s.src, "chosen", "safe\n")
			s.json(t, "sync", "--apply", "chosen").expect(t, true, "", "chosen")
		})
	}
	t.Run("literal external prefix", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, ".chezmoiroot", "root\n")
		save(t, s.src, "root/literal_external_pkg/file", "safe\n")
		s.json(t, "sync", "--apply").expect(t, true, "", "external_pkg/file")
		checkFile(t, s.home, "external_pkg/file", "safe\n")
	})
	for _, name := range []string{"directory", "ancestor", "relative chain", "config file"} {
		t.Run("dangling config alias "+name, func(t *testing.T) {
			s := newSandbox(t, bin)
			extra := filepath.Join(s.root, "extra")
			s.env = append(s.env, "XDG_CONFIG_DIRS="+extra)
			link := filepath.Join(extra, "chezmoi")
			target := filepath.Join(s.home, "other-settings")
			switch name {
			case "ancestor":
				link = extra
			case "relative chain":
				if err := os.Symlink(target, filepath.Join(s.root, "indirect")); err != nil {
					t.Skipf("symlink permission: %v", err)
				}
				target = filepath.Join("..", "indirect")
			case "config file":
				link = filepath.Join(link, "chezmoi.toml")
			}
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Skipf("symlink permission: %v", err)
			}
			save(t, s.src, "other-settings", "invalid config\n")
			save(t, s.src, "unrelated", "ordinary file\n")
			s.json(t, "status").plan(t, "apply other-settings", "apply unrelated")
			if name == "config file" {
				// A dangling active file already blocks writes independently
				// of the search directory checks.
				s.json(t, "sync", "--apply", "other-settings").expect(t, false, "cannot resolve the active chezmoi configuration")
				wantMissing(t, s.home, "other-settings")
				return
			}
			s.json(t, "sync", "--dry-run").expect(t, false, "review required for changes to the chezmoi config")
			s.json(t, "sync", "--apply", "other-settings").expect(t, false, "review required for changes to the chezmoi config")
			wantMissing(t, s.home, "other-settings")
			s.json(t, "sync", "--apply", "unrelated").expect(t, true, "", "unrelated")
			s.json(t, "status").plan(t, "apply other-settings")
		})
	}
	for _, dir := range []string{".config", "extra"} {
		t.Run("config directory as file "+dir, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.env = append(s.env, "XDG_CONFIG_DIRS="+filepath.Join(s.home, "extra"))
			if err := os.MkdirAll(filepath.Join(s.home, dir), 0o700); err != nil {
				t.Fatal(err)
			}
			save(t, s.src, strings.Replace(dir, ".", "dot_", 1)+"/chezmoi", "data\n")
			s.json(t, "sync", "--dry-run").expect(t, false, "review required for changes to the chezmoi config")
			s.json(t, "sync", "--apply").expect(t, false, "review required for changes to the chezmoi config")
			wantMissing(t, s.home, dir+"/chezmoi")
			s.json(t, "status").plan(t, "apply "+dir+"/chezmoi")
		})
	}
	t.Run("config path as parent", func(t *testing.T) {
		s := newSandbox(t, bin)
		save(t, s.src, "dot_config/chezmoi/chezmoi.toml/file", "data\n")
		preview := s.json(t, "sync", "--dry-run")
		result := s.json(t, "sync", "--apply")
		wantMissing(t, s.home, ".config/chezmoi/chezmoi.toml")
		preview.expect(t, false, "review required for changes to the chezmoi config")
		result.expect(t, false, "review required for changes to the chezmoi config")
		s.json(t, "status").plan(t, "apply .config/chezmoi/chezmoi.toml/file")
	})
	for _, kind := range []string{"plain", "dynamic"} {
		t.Run("truncated managed entries "+kind, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "a", "safe\n")
			save(t, s.src, "create_b", "created only once\n")
			save(t, s.src, "z", marker+"\n")
			if kind == "dynamic" {
				save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\n{{ if ne .chezmoi.command \"managed\" }}b{{ end }}\n")
			}
			if err := os.Mkdir(filepath.Join(s.home, "b"), 0o700); err != nil {
				t.Fatal(err)
			}
			plan := s.json(t, "status")
			preview := s.json(t, "sync", "--dry-run")
			apply := s.json(t, "sync", "--apply")
			wantMissing(t, s.home, "a")
			wantMissing(t, s.home, "z")
			for _, result := range []report{plan, preview, apply} {
				result.expect(t, false, "incomplete managed")
			}
			s.json(t, "sync", "--dry-run", "a").expect(t, true, "")
			s.json(t, "sync", "--apply", "a").expect(t, false, "incomplete managed")
			wantMissing(t, s.home, "a")
			s.json(t, "status").expect(t, false, "incomplete managed")
			save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\nb\n")
			s.json(t, "status").plan(t, "apply a", "apply z")
		})
	}
	for _, kind := range []string{"invalid manifest", "unreadable", "nested pattern"} {
		t.Run("ignored directory "+kind, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "chosen", "safe\n")
			save(t, s.src, ".chezmoiignore", ".betterleaks*.toml\nignored/\n")
			switch kind {
			case "invalid manifest":
				save(t, s.src, "ignored/.chezmoiexternal.toml", "invalid toml")
			case "unreadable":
				requireUnix(t)
				path := filepath.Join(s.src, "ignored")
				if err := os.Mkdir(path, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(path, 0o700) })
				if _, err := os.ReadDir(path); err == nil {
					t.Skip("user can read mode 000 directories")
				}
				save(t, s.src, ".chezmoiexternal.toml", "# empty manifest\n")
			case "nested pattern":
				save(t, s.src, "dot_config/.chezmoiignore", "cache-*/ # generated\n")
				save(t, s.src, "dot_config/private_cache-1/.chezmoiexternal.yaml", "{{ invalid }}")
			}
			s.tool(t, "chezmoi", "managed")
			plan := s.json(t, "status", "chosen")
			apply := s.json(t, "sync", "--apply", "chosen")
			plan.expect(t, false, "")
			plan.plan(t, "apply chosen")
			apply.expect(t, true, "", "chosen")
			checkFile(t, s.home, "chosen", "safe\n")
		})
	}
	for _, tc := range []struct{ name, file, body string }{
		{"default", "chezmoi.toml", "[git]\nautoAdd=true\nautoCommit=true\n"},
		{"fallback", "chezmoi.yaml", "git:\n  autoAdd: true\n"},
	} {
		t.Run("config directory alias "+tc.name, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.baseline(t, "z")
			save(t, s.home, "z", "edited\n")
			dir := filepath.Join(s.home, ".config", "chezmoi")
			if tc.name == "fallback" {
				extra := filepath.Join(s.home, "extra")
				s.env = append(s.env, "XDG_CONFIG_DIRS="+extra)
				dir = filepath.Join(extra, "chezmoi")
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(s.home, "configs")
			if err := os.Rename(dir, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, dir); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symlink permission: %v", err)
				}
				t.Fatal(err)
			}
			save(t, s.src, "configs/"+tc.file, tc.body)
			preview := s.json(t, "sync", "--dry-run")
			result := s.json(t, "sync", "--apply")
			wantMissing(t, target, tc.file)
			checkFile(t, s.src, "z", "before\n")
			preview.expect(t, false, "review required for changes to the chezmoi config")
			result.expect(t, false, "review required for changes to the chezmoi config")
			s.json(t, "status", "z").plan(t, "re-add z")
		})
	}
	t.Run("sample config outside search path", func(t *testing.T) {
		s := newSandbox(t, bin)
		const path = "sample/chezmoi/chezmoi.toml"
		save(t, s.src, path, "# example\n")
		s.json(t, "sync", "--apply", path).expect(t, true, "", path)
		checkFile(t, s.home, path, "# example\n")
	})
	for _, name := range []string{".chezmoiexternal.toml.bak", ".chezmoiexternals/.gitkeep", ".chezmoiexternals/.hidden.toml"} {
		t.Run("ignored external "+name, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, "a", "pending\n")
			save(t, s.src, name, "{{ invalid }}")
			if managed := s.tool(t, "chezmoi", "managed"); managed != "a" {
				t.Fatalf("unexpected managed files %q", managed)
			}
			plan := s.json(t, "status", "a")
			result := s.json(t, "sync", "--apply", "a")
			plan.expect(t, false, "")
			plan.plan(t, "apply a")
			result.expect(t, true, "", "a")
			checkFile(t, s.home, "a", "pending\n")
		})
	}
	for _, direction := range []string{"apply", "re-add"} {
		t.Run("remapped "+direction, func(t *testing.T) {
			s := newSandbox(t, bin)
			save(t, s.src, ".chezmoiroot", "first\n")
			s.baseline(t, "first/item", "second/item")
			home, source := "edited\n", "before\n"
			if direction == "apply" {
				home, source = "before\n", "edited\n"
				save(t, s.src, "first/item", source)
				save(t, s.src, "second/item", source)
			} else {
				save(t, s.home, "item", home)
			}
			baseline := func() string {
				return s.tool(t, "chezmoi", "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(filepath.Join(s.home, "item")))
			}
			before := baseline()
			p := s.probe(t, "remap")
			p.env = append(p.env, "TEST_SYNC_SOURCE="+s.src)
			r := p.json(t, "sync", "--apply", "item")
			if !strings.Contains(p.calls(t), "remapped") {
				t.Fatal("source was not remapped")
			}
			checkFile(t, s.home, "item", home)
			checkFile(t, s.src, "first/item", source)
			checkFile(t, s.src, "second/item", source)
			if baseline() != before || len(r.Unverified)+len(r.Recovery) > 0 {
				t.Error("recorded a write to a stale mapping")
			}
			r.expect(t, false, "source mapping changed")
			if len(snapshotIDs(t, s)) != 0 {
				t.Error("stale mapping consumed a snapshot slot")
			}
		})
		t.Run("active config alias "+direction, func(t *testing.T) {
			s := newSandbox(t, bin)
			const original = "# original\n"
			const edit = "# new configuration\n"
			save(t, s.src, "profile.toml", original)
			s.tool(t, "chezmoi", "apply")
			from, to := s.src, s.home
			if direction == "re-add" {
				from, to = s.home, s.src
			}
			active := s.tool(t, "chezmoi", "execute-template", "{{ .chezmoi.configFile }}")
			rel, err := filepath.Rel(s.root, active)
			if err != nil || !filepath.IsLocal(rel) {
				t.Fatal("config is outside the sandbox")
			}
			if err := os.MkdirAll(filepath.Dir(active), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(to, "profile.toml"), active); err != nil {
				if runtime.GOOS == "windows" {
					t.Skipf("symlink permission: %v", err)
				}
				t.Fatal(err)
			}
			save(t, from, "profile.toml", edit)
			for _, flag := range []string{"--dry-run", "--apply"} {
				r := s.json(t, "sync", flag)
				checkFile(t, to, "profile.toml", original)
				checkFile(t, from, "profile.toml", edit)
				r.expect(t, false, "review required for changes to the chezmoi config")
			}
		})
	}
	for _, scope := range []string{"all", "explicit"} {
		t.Run("parent only "+scope, func(t *testing.T) {
			s := newSandbox(t, bin)
			const body = `{{ if stat (joinPath .chezmoi.homeDir "subdir") }}new{{ else }}old{{ end }}`
			save(t, s.src, "z.tmpl", body)
			s.tool(t, "chezmoi", "apply")
			save(t, s.src, "subdir/test.tmpl", body)
			args := []string{"sync", "--apply"}
			var remaining []string
			if scope == "explicit" {
				args = append(args, "subdir/test")
			} else {
				remaining = []string{"z"}
			}
			r := s.json(t, args...)
			r.expect(t, true, "changed since planning")
			if !slices.Equal(r.Failed, []string{"subdir/test"}) || !slices.Equal(r.Remaining, remaining) {
				t.Fatalf("unexpected result: %+v", r)
			}
			wantMissing(t, s.home, "subdir/test")
			checkFile(t, s.home, "z", "old")
			s.json(t, "status").plan(t, "apply subdir/test", "apply z")
		})
	}
	for _, side := range []string{"home", "source"} {
		t.Run("F08 path rules "+side, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.baseline(t, "dot_first", "dot_test")
			save(t, s.src, "dot_first", "safe change\n")
			from, to, rule := s.home, s.src, "^dot_test$"
			input, target := ".test", "dot_test"
			if side == "source" {
				from, to, rule = s.src, s.home, `^\.test$`
				input, target = target, input
			}
			save(t, from, input, marker)
			save(t, s.src, ".betterleaks.local.toml", `[[rules]]
id = 'path-rule'
description = 'synthetic path rule'
regex = 'TEST_BLOCK_[0-9]{5}'
path = '`+rule+`'
`)
			r := s.json(t, "sync", "--apply", ".first", ".test")
			r.expect(t, false, "betterleaks finding")
			checkFile(t, s.home, ".first", "before\n")
			checkFile(t, to, target, "before\n")
			checkFile(t, from, input, marker)
		})
	}
	for _, dependency := range []string{"source", "home", "independent"} {
		t.Run("F09 "+dependency, func(t *testing.T) {
			requireReplacement(t)
			s := newSandbox(t, bin)
			s.baseline(t, "a.tmpl", "z")
			if dependency == "source" {
				save(t, s.home, ".config/chezmoi/chezmoi.toml", "[verify]\nexclude=['templates']\n")
			}
			save(t, s.home, "z", "edited\n")
			want := []string{"a", "z"}
			body := "constant"
			switch dependency {
			case "source":
				// Both files start with the same contents. Ensure a must be written first.
				body = `include: {{ include "z" }}`
			case "home":
				save(t, s.src, "b", "created")
				want = append(want, "b")
				body = `{{ if stat (joinPath .chezmoi.homeDir "b") }}new{{ else }}old{{ end }}`
			}
			save(t, s.src, "a.tmpl", body)
			r := s.json(t, "sync", "--apply")
			verify := s.run(t, "chezmoi", "verify", "--exclude=none", "--", filepath.Join(s.home, "a"))
			after := s.json(t, "status")
			after.expect(t, false, "")
			if dependency == "independent" {
				r.expect(t, true, "", want...)
				if verify.code != 0 {
					t.Fatal("independent file failed verification")
				}
				after.plan(t)
				if len(r.Unverified) != 0 {
					t.Fatal("successful sync reported unverified files")
				}
				return
			}
			r.expect(t, true, "final verification failed", want[1:]...)
			if !slices.Equal(r.Unverified, []string{"a"}) || verify.code != 1 {
				t.Fatalf("unverified=%q, final verify exit=%d", r.Unverified, verify.code)
			}
			after.plan(t, "apply a")
			checkFile(t, s.src, "z", "edited\n")
			if dependency == "home" {
				checkFile(t, s.home, "b", "created")
				checkFile(t, s.home, "a", "old")
			} else {
				checkFile(t, s.home, "a", "include: before\n")
			}
		})
	}
}
