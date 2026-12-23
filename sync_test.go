package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fixture struct {
	client
	src, dest, conf string
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || string(b) != want {
		t.Fatalf("unexpected contents for %s: %v", filepath.Base(path), err)
	}
}

func setup(t *testing.T) fixture {
	t.Helper()
	for _, tool := range []string{"chezmoi", "betterleaks"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	root := t.TempDir()
	src, dest := filepath.Join(root, "src"), filepath.Join(root, "home")
	for _, dir := range []string{src, dest} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	conf := filepath.Join(root, "config.toml")
	put(t, conf, "")
	put(t, filepath.Join(src, ".betterleaks.toml"), `[[rules]]
id = "test-finding"
description = "synthetic marker"
regex = 'TEST_BLOCK_[0-9]{5}'
`)
	put(t, filepath.Join(src, ".chezmoiignore"), ".betterleaks*.toml\n")
	return fixture{client{[]string{
		"--config", conf, "--source", src, "--working-tree", src, "--destination", dest,
		"--cache", filepath.Join(root, "cache"), "--persistent-state", filepath.Join(root, "state"),
	}}, src, dest, conf}
}

func (f fixture) baseline(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		put(t, filepath.Join(f.src, path), "original\n")
	}
	if _, err := f.output("apply"); err != nil {
		t.Fatal(err)
	}
}

func TestBidirectionalSync(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_local file", "remote", "rendered.tmpl")
	put(t, filepath.Join(f.dest, ".local file"), "local edit\n")
	put(t, filepath.Join(f.src, "remote"), "source edit\n")
	put(t, filepath.Join(f.src, "rendered.tmpl"), `{{ "rendered value" }}`)
	put(t, filepath.Join(f.src, "dot_config", "sub", "new"), "new\n")

	var preview report
	if err := run(f.client, "sync", nil, false, true, &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Checked || len(preview.Changes) != 4 || len(preview.Applied) != 0 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	expect(t, filepath.Join(f.src, "dot_local file"), "original\n")
	expect(t, filepath.Join(f.dest, "remote"), "original\n")
	if _, err := os.Stat(filepath.Join(f.dest, ".config")); !os.IsNotExist(err) {
		t.Fatal("dry-run created a directory")
	}

	var result report
	if err := run(f.client, "sync", nil, true, false, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Applied) != 4 {
		t.Fatalf("applied: %v", result.Applied)
	}
	expect(t, filepath.Join(f.src, "dot_local file"), "local edit\n")
	expect(t, filepath.Join(f.dest, "remote"), "source edit\n")
	expect(t, filepath.Join(f.dest, "rendered"), "rendered value")
	expect(t, filepath.Join(f.dest, ".config", "sub", "new"), "new\n")
	var after report
	if err := run(f.client, "status", nil, false, false, &after); err != nil || len(after.Changes) > 0 {
		t.Fatalf("not converged: %+v, %v", after, err)
	}
}

func TestReviewAndSelection(t *testing.T) {
	f := setup(t)
	f.baseline(t, "both", "lost", "local.tmpl", "safe")
	put(t, filepath.Join(f.src, "both"), "from source")
	put(t, filepath.Join(f.dest, "both"), "from home")
	put(t, filepath.Join(f.dest, "local"), "edited template")
	put(t, filepath.Join(f.src, "unknown"), "new source")
	put(t, filepath.Join(f.dest, "unknown"), "pre-existing")
	put(t, filepath.Join(f.src, "safe"), "selected")
	put(t, filepath.Join(f.src, "run_once_step.sh"), "exit 1\n")
	put(t, filepath.Join(f.src, "symlink_link"), "safe")
	if err := os.Remove(filepath.Join(f.dest, "lost")); err != nil {
		t.Fatal(err)
	}
	var result report
	if err := run(f.client, "sync", nil, true, false, &result); err == nil || !strings.Contains(err.Error(), "review required") {
		t.Fatalf("expected review, got %v", err)
	}
	if len(result.Changes) != 7 {
		t.Fatalf("changes: %+v", result.Changes)
	}
	for _, item := range result.Changes {
		if item.Path != "safe" && item.Action != review {
			t.Fatalf("unsafe action: %+v", item)
		}
	}
	expect(t, filepath.Join(f.dest, "safe"), "original\n")
	if err := run(f.client, "sync", []string{"safe"}, true, false, &report{}); err != nil {
		t.Fatal(err)
	}
	expect(t, filepath.Join(f.dest, "safe"), "selected")
	expect(t, filepath.Join(f.dest, "unknown"), "pre-existing")
	expect(t, filepath.Join(f.dest, "both"), "from home")
	expect(t, filepath.Join(f.src, "both"), "from source")
}

func TestBetterleaksBlocksBeforeWriting(t *testing.T) {
	for _, side := range []string{"home", "source"} {
		t.Run(side, func(t *testing.T) {
			f := setup(t)
			f.baseline(t, "a", "b")
			put(t, filepath.Join(f.src, "a"), "safe change")
			from, to := f.dest, f.src
			if side == "source" {
				from, to = to, from
			}
			const marker = "TEST_BLOCK_12345"
			put(t, filepath.Join(from, "b"), marker)
			var result report
			err := run(f.client, "sync", nil, true, false, &result)
			if err == nil || !strings.Contains(err.Error(), "betterleaks finding") {
				t.Fatalf("expected finding, got %v", err)
			}
			result.Error = err.Error()
			data, err := json.Marshal(result)
			if err != nil || strings.Contains(string(data), marker) {
				t.Fatal("invalid or unredacted report")
			}
			expect(t, filepath.Join(f.dest, "a"), "original\n")
			expect(t, filepath.Join(to, "b"), "original\n")
		})
	}
}

func TestPlanInvalidated(t *testing.T) {
	f := setup(t)
	f.baseline(t, "example")
	put(t, filepath.Join(f.dest, "example"), "home edit")
	cfg, err := f.config()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.plan(cfg, nil)
	if err != nil || len(plan) != 1 || plan[0].Action != capture {
		t.Fatalf("unexpected plan: %v %v", plan, err)
	}
	put(t, filepath.Join(f.src, "example"), "later source edit")
	if err := f.writeFile(cfg, plan[0]); err == nil {
		t.Fatal("stale plan accepted")
	}
	expect(t, filepath.Join(f.src, "example"), "later source edit")
}

func TestNoImplicitGitWrites(t *testing.T) {
	f := setup(t)
	if err := run(f.client, "update", nil, false, false, &report{}); err == nil {
		t.Fatal("update allowed without an upstream")
	}
	put(t, f.conf, "[git]\nautoPush = true\n")
	if _, err := f.config(); err == nil {
		t.Fatal("autoPush accepted")
	}
}

// A local tracking branch exercises the real chezmoi pull without a remote.
func TestUpdateThenReview(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	f := setup(t)
	// A pre-push hook can export paths belonging to the caller's repository.
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES"} {
		if value, ok := os.LookupEnv(key); ok {
			t.Setenv(key, value)
			if err := os.Unsetenv(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = f.src
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, output)
		}
	}
	git("init", "-b", "shared")
	git("config", "user.name", "Fixture")
	git("config", "user.email", "fixture@example.invalid")
	git("config", "core.autocrlf", "false")
	f.baseline(t, "example")
	git("add", ".")
	git("commit", "-m", "initial")
	git("branch", "--track", "local", "shared")
	put(t, filepath.Join(f.src, "example"), "incoming\n")
	git("commit", "-am", "change")
	git("switch", "local")
	put(t, filepath.Join(f.dest, "example"), "home edit\n")
	if err := run(f.client, "sync", nil, true, false, &report{}); err == nil || !strings.Contains(err.Error(), "behind") {
		t.Fatalf("expected stale checkout protection, got %v", err)
	}
	var result report
	if err := run(f.client, "update", nil, false, false, &result); err != nil {
		t.Fatal(err)
	}
	expect(t, filepath.Join(f.dest, "example"), "home edit\n")
	expect(t, filepath.Join(f.src, "example"), "incoming\n")
	if result.Git.Behind != 0 || len(result.Changes) != 1 || result.Changes[0].Action != review {
		t.Fatalf("expected conflict after pull: %+v", result)
	}
	put(t, filepath.Join(f.src, "example"), "uncommitted")
	if err := run(f.client, "update", nil, false, false, &report{}); err == nil {
		t.Fatal("unexpected update with a dirty working tree")
	}
	git("commit", "-am", "local edit")
	git("switch", "shared")
	put(t, filepath.Join(f.src, "example"), "different edit")
	git("commit", "-am", "shared edit")
	cmd := exec.Command("git", "merge", "local")
	cmd.Dir = f.src
	if err := cmd.Run(); err == nil {
		t.Fatal("expected conflicting edits")
	}
	if err := run(f.client, "sync", nil, true, false, &report{}); err == nil || !strings.Contains(err.Error(), "Git conflicts") {
		t.Fatalf("expected conflict protection, got %v", err)
	}
	expect(t, filepath.Join(f.dest, "example"), "home edit\n")
}
