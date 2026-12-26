package syncer

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const supportsReplacement = runtime.GOOS == "linux" || runtime.GOOS == "windows"

type fixture struct {
	Client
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
	if testing.Short() {
		t.Skip("requires external commands")
	}
	if _, err := exec.LookPath("chezmoi"); err != nil {
		t.Fatalf("install chezmoi for integration tests or use -short: %v", err)
	}
	root := t.TempDir()
	// Only inherit process-launch essentials. In particular, GIT_CONFIG
	// and GIT_TEMPLATE_DIR can redirect writes or install hooks at init.
	for _, pair := range os.Environ() {
		key, value, _ := strings.Cut(pair, "=")
		switch strings.ToUpper(key) {
		case "", "PATH", "SYSTEMROOT", "PATHEXT", "COMSPEC", "TEMP", "TMP", "TMPDIR":
			continue
		}
		t.Setenv(key, value)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", root)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	src, dest := filepath.Join(root, "src"), filepath.Join(root, "home")
	t.Setenv("HOME", dest)
	t.Setenv("USERPROFILE", dest)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("APPDATA", filepath.Join(root, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "local"))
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
	return fixture{Client{[]string{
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

	preview, err := f.Run(Request{Command: "sync", DryRun: true})
	if err != nil {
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

	result, err := f.Run(Request{Command: "sync", Apply: true})
	if !supportsReplacement {
		if !errors.Is(err, errors.ErrUnsupported) ||
			!slices.Equal(result.Applied, []string{".config/sub/new"}) ||
			!slices.Equal(result.Failed, []string{".local file"}) {
			t.Fatalf("expected creation followed by replacement refusal, got %+v, %v", result, err)
		}
		expect(t, filepath.Join(f.dest, ".config/sub/new"), "new\n")
		expect(t, filepath.Join(f.src, "dot_local file"), "original\n")
		expect(t, filepath.Join(f.dest, ".local file"), "local edit\n")
		expect(t, filepath.Join(f.dest, "remote"), "original\n")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(result.Applied)
	if !slices.Equal(result.Applied, []string{".config/sub/new", ".local file", "remote", "rendered"}) {
		t.Fatalf("applied: %v", result.Applied)
	}
	expect(t, filepath.Join(f.src, "dot_local file"), "local edit\n")
	expect(t, filepath.Join(f.dest, "remote"), "source edit\n")
	expect(t, filepath.Join(f.dest, "rendered"), "rendered value")
	expect(t, filepath.Join(f.dest, ".config", "sub", "new"), "new\n")
	after, err := f.Run(Request{Command: "status"})
	if err != nil || len(after.Changes) > 0 {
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
	result, err := f.Run(Request{Command: "sync", Apply: true})
	if err == nil || !strings.Contains(err.Error(), "review required") {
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
	_, err = f.Run(Request{Command: "sync", Paths: []string{"safe"}, Apply: true})
	if !supportsReplacement {
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("expected replacement refusal, got %v", err)
		}
		expect(t, filepath.Join(f.dest, "safe"), "original\n")
	} else if err != nil {
		t.Fatal(err)
	} else {
		expect(t, filepath.Join(f.dest, "safe"), "selected")
	}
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
			for _, req := range []Request{
				{Command: "sync"},
				{Command: "sync", DryRun: true},
				{Command: "sync", Apply: true},
			} {
				result, err := f.Run(req)
				if err == nil || !strings.Contains(err.Error(), "betterleaks finding") {
					t.Fatalf("%+v: expected finding, got %v", req, err)
				}
				if result.Checked || len(result.Applied) != 0 {
					t.Fatal("failed scan reported checks or writes as successful")
				}
				result.Error = err.Error()
				data, err := json.Marshal(result)
				if err != nil || strings.Contains(string(data), marker) {
					t.Fatal("invalid or unredacted report")
				}
				expect(t, filepath.Join(f.dest, "a"), "original\n")
				expect(t, filepath.Join(to, "b"), "original\n")
			}
		})
	}
}

func TestRejectNonText(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"NUL", "before\x00after"},
		{"invalid UTF-8", "\xff"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			f.baseline(t, "a", "b")
			put(t, filepath.Join(f.src, "a"), "safe change")
			put(t, filepath.Join(f.dest, "b"), tc.body)
			r, err := f.Run(Request{Command: "sync", Apply: true})
			if err == nil || !strings.Contains(err.Error(), "text file") || r.Checked || len(r.Applied) != 0 {
				t.Fatalf("expected non-text rejection before writing, got %v", err)
			}
			expect(t, filepath.Join(f.dest, "a"), "original\n")
			expect(t, filepath.Join(f.src, "b"), "original\n")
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
	if err := cfg.openRoots(); err != nil {
		t.Fatal(err)
	}
	defer cfg.closeRoots()
	plan, err := f.plan(cfg, nil, true)
	if err != nil || len(plan) != 1 || plan[0].Action != capture {
		t.Fatalf("unexpected plan: %v %v", plan, err)
	}
	for _, side := range []string{"source", "home"} {
		t.Run(side, func(t *testing.T) {
			src, home := "original\n", "home edit"
			if side == "source" {
				src = "later source edit"
			} else {
				home = "later home edit"
			}
			put(t, filepath.Join(f.src, "example"), src)
			put(t, filepath.Join(f.dest, "example"), home)
			if err := f.writeFile(cfg, plan[0], &Report{}); err == nil || !strings.Contains(err.Error(), "changed since planning") {
				t.Fatalf("expected stale plan rejection, got %v", err)
			}
			expect(t, filepath.Join(f.src, "example"), src)
			expect(t, filepath.Join(f.dest, "example"), home)
		})
	}
}

func TestNoImplicitGitWrites(t *testing.T) {
	f := setup(t)
	if _, err := f.Run(Request{Command: "update"}); err == nil || !strings.Contains(err.Error(), "clean checkout") {
		t.Fatalf("expected update precondition failure outside a repository, got %v", err)
	}
	for _, setting := range []string{"autoAdd", "autoCommit", "autoPush"} {
		put(t, f.conf, "[git]\n"+setting+" = true\n")
		if _, err := f.config(); err == nil || !strings.Contains(err.Error(), "git automation") {
			t.Fatalf("expected %s rejection, got %v", setting, err)
		}
	}
	put(t, f.conf, "[update]\ncommand = 'custom-update'\n")
	if _, err := f.Run(Request{Command: "update"}); err == nil || !strings.Contains(err.Error(), "default chezmoi update command") {
		t.Fatalf("expected custom update command rejection, got %v", err)
	}
}

// A local tracking branch exercises the real chezmoi pull without a remote.
func TestUpdateThenReview(t *testing.T) {
	// Git would copy this sentinel into .git and redirect config writes
	// outside the checkout if the fixture inherited either setting.
	outside := t.TempDir()
	external := filepath.Join(outside, "config")
	template := filepath.Join(outside, "template")
	put(t, external, "# outside\n")
	put(t, filepath.Join(template, "hooks", "sentinel"), "outside")
	t.Setenv("GIT_CONFIG", external)
	t.Setenv("GIT_TEMPLATE_DIR", template)
	f := setup(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatalf("install git for integration tests or use -short: %v", err)
	}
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
	expect(t, external, "# outside\n")
	if _, err := os.Lstat(filepath.Join(f.src, ".git", "hooks", "sentinel")); !os.IsNotExist(err) {
		t.Fatal("Git imported the caller's hook template")
	}
	f.baseline(t, "example")
	git("add", ".")
	git("commit", "-m", "initial")
	git("branch", "--track", "local", "shared")
	put(t, filepath.Join(f.src, "example"), "incoming\n")
	git("commit", "-am", "change")
	git("switch", "local")
	put(t, filepath.Join(f.dest, "example"), "home edit\n")
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "behind") {
		t.Fatalf("expected stale checkout protection, got %v", err)
	}
	result, err := f.Run(Request{Command: "update"})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, filepath.Join(f.dest, "example"), "home edit\n")
	expect(t, filepath.Join(f.src, "example"), "incoming\n")
	if result.Git.Behind != 0 || len(result.Changes) != 1 || result.Changes[0].Action != review {
		t.Fatalf("expected conflict after pull: %+v", result)
	}
	put(t, filepath.Join(f.src, "example"), "uncommitted")
	if _, err := f.Run(Request{Command: "update"}); err == nil {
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
	if _, err := f.Run(Request{Command: "sync", Apply: true}); err == nil || !strings.Contains(err.Error(), "Git conflicts") {
		t.Fatalf("expected conflict protection, got %v", err)
	}
	expect(t, filepath.Join(f.dest, "example"), "home edit\n")
}

func TestNextEditUsesLastPublishedVersion(t *testing.T) {
	f := setup(t)
	f.baseline(t, "sample")
	for _, step := range []struct {
		from, to, text, action string
	}{
		{f.dest, f.src, "one", capture},
		{f.src, f.dest, "two", deploy},
		{f.dest, f.src, "three", capture},
	} {
		put(t, filepath.Join(step.from, "sample"), step.text)
		result, err := f.Run(Request{Command: "sync", Apply: true})
		if !supportsReplacement {
			if !errors.Is(err, errors.ErrUnsupported) || len(result.Applied) != 0 {
				t.Fatalf("expected replacement refusal, got %+v, %v", result, err)
			}
			expect(t, filepath.Join(step.to, "sample"), "original\n")
			expect(t, filepath.Join(step.from, "sample"), step.text)
			return
		}
		if err != nil || len(result.Changes) != 1 || result.Changes[0].Action != step.action ||
			!slices.Equal(result.Applied, []string{"sample"}) || len(result.Unverified) != 0 {
			t.Fatalf("expected a verified %s, got %+v, %v", step.action, result, err)
		}
		expect(t, filepath.Join(step.to, "sample"), step.text)
	}
}
