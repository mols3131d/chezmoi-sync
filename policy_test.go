package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSyncPolicies(t *testing.T) {
	bin := buildCLI(t)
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
