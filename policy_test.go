//go:build contracts

package main

import (
	"path/filepath"
	"testing"
)

// These observations distinguish possible policies. They don't require
// either path policy or automatic reapplication of dependent templates.
func TestPolicyDiagnostics(t *testing.T) {
	bin := buildCLI(t)
	for _, side := range []string{"home", "source"} {
		t.Run("F08 path rules "+side, func(t *testing.T) {
			s := newSandbox(t, bin)
			source, destination := "dot_test", ".test"
			if side == "source" {
				source, destination = "example", "example"
			}
			s.baseline(t, source)
			from, to, rule := s.home, s.src, source
			if side == "source" {
				from, to, rule = s.src, s.home, destination
			}
			save(t, from, destination, marker)
			save(t, s.src, ".betterleaks.local.toml", `[[rules]]
id = 'path-rule'
description = 'synthetic path rule'
regex = 'TEST_BLOCK_[0-9]{5}'
path = '`+rule+`'
`)
			r := s.json(t, "sync", "--apply", destination)
			if r.Error != "" {
				r.expect(t, false, "betterleaks finding")
				checkFile(t, to, rule, "before\n")
				t.Log("blocked before writing")
				return
			}
			r.expect(t, true, "", destination)
			checkFile(t, to, rule, marker)
			result := s.run(t, "betterleaks", "fs", "--config", filepath.Join(s.src, ".betterleaks.local.toml"),
				"--redact", "--validate=false", "--analyze=false", "--exit-code=42", "--", filepath.Join(to, rule))
			if result.code != 42 {
				t.Fatalf("target rule did not detect the synthetic marker: %d", result.code)
			}
			t.Log("sync succeeded, target path scan detected the marker")
		})
	}
	for _, dependency := range []string{"source", "home", "independent"} {
		t.Run("F09 "+dependency, func(t *testing.T) {
			s := newSandbox(t, bin)
			s.baseline(t, "a.tmpl", "z")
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
			if r.Error == "" {
				r.expect(t, true, "", want...)
			}
			verify := s.run(t, "chezmoi", "verify", "--", filepath.Join(s.home, "a"))
			after := s.json(t, "status")
			after.expect(t, false, "")
			if dependency == "independent" {
				r.expect(t, true, "", want...)
				if verify.code != 0 {
					t.Fatal("independent file failed verification")
				}
				after.plan(t)
			}
			t.Logf("sync error=%q, verified paths=%v, final verify exit=%d, pending=%v", r.Error, r.Applied, verify.code, after.Changes)
		})
	}
}
