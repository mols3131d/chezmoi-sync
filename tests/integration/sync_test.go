package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/syncer"
	"github.com/mols3131d/chezmoi-sync/internal/testenv"
)

type fixture struct {
	syncer.Client
	src, dest string
}

func put(t *testing.T, path, data string) {
	t.Helper()
	testenv.Put(t, path, data)
}

func expect(t *testing.T, path, want string) {
	t.Helper()
	testenv.Expect(t, path, want)
}

func setup(t *testing.T) fixture {
	t.Helper()
	src, dest, conf := testenv.Setup(t)
	put(t, conf, fmt.Sprintf("sourceDir = %q\n", filepath.ToSlash(src)))
	data, err := exec.CommandContext(t.Context(), "chezmoi", "dump-config", "--format=json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ SourceDir, WorkingTree, DestDir string }
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(cfg.SourceDir) != src || filepath.Clean(cfg.WorkingTree) != src || filepath.Clean(cfg.DestDir) != dest {
		t.Fatal("chezmoi paths escaped the test fixture")
	}
	return fixture{src: src, dest: dest}
}

func (f fixture) baseline(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		put(t, filepath.Join(f.src, path), "original\n")
	}
	if err := exec.CommandContext(t.Context(), "chezmoi", "--no-tty", "--force=false", "apply").Run(); err != nil {
		t.Fatal(err)
	}
}

func TestBidirectionalSync(t *testing.T) {
	f := setup(t)
	f.baseline(t, "dot_local file", "remote", "rendered.tmpl", "binary")
	put(t, filepath.Join(f.dest, ".local file"), "local edit\n")
	put(t, filepath.Join(f.src, "remote"), "source edit\n")
	const binary = "\x00\xff\xfe\x80"
	put(t, filepath.Join(f.src, "binary"), binary)
	put(t, filepath.Join(f.src, "rendered.tmpl"), `{{ "rendered value" }}`)
	put(t, filepath.Join(f.src, "dot_config", "sub", "new"), "new\n")

	preview, err := f.Run(syncer.Request{Command: "sync", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Checked || len(preview.Changes) != 5 || len(preview.Applied) != 0 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	expect(t, filepath.Join(f.src, "dot_local file"), "original\n")
	expect(t, filepath.Join(f.dest, "remote"), "original\n")
	if _, err := os.Stat(filepath.Join(f.dest, ".config")); !os.IsNotExist(err) {
		t.Fatal("dry-run created a directory")
	}

	result, err := f.Run(syncer.Request{Command: "sync", Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(result.Applied)
	if !slices.Equal(result.Applied, []string{".config/sub/new", ".local file", "binary", "remote"}) {
		t.Fatalf("applied: %v", result.Applied)
	}
	expect(t, filepath.Join(f.src, "dot_local file"), "local edit\n")
	expect(t, filepath.Join(f.dest, "remote"), "source edit\n")
	expect(t, filepath.Join(f.dest, "binary"), binary)
	expect(t, filepath.Join(f.dest, "rendered"), "original\n")
	expect(t, filepath.Join(f.dest, ".config", "sub", "new"), "new\n")
	after, err := f.Run(syncer.Request{Command: "status"})
	if err != nil || len(after.Changes) != 1 || after.Changes[0].Path != "rendered" || after.Changes[0].Action != "review" {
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
	result, err := f.Run(syncer.Request{Command: "sync", Apply: true})
	if err != nil || !slices.Equal(result.Applied, []string{"safe"}) {
		t.Fatalf("expected only safe to be applied: %+v, %v", result, err)
	}
	changes := make([]string, 0, len(result.Changes))
	for _, item := range result.Changes {
		changes = append(changes, item.Action+" "+item.Path)
	}
	slices.Sort(changes)
	want := []string{"apply safe", "review both", "review link", "review local", "review lost", "review step.sh", "review unknown"}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes: got %q, want %q", changes, want)
	}
	expect(t, filepath.Join(f.dest, "safe"), "selected")
	expect(t, filepath.Join(f.dest, "unknown"), "pre-existing")
	expect(t, filepath.Join(f.dest, "both"), "from home")
	expect(t, filepath.Join(f.src, "both"), "from source")
}

func TestNextEditUsesLastPublishedVersion(t *testing.T) {
	f := setup(t)
	f.baseline(t, "sample")
	for _, step := range []struct {
		from, to, text, action string
	}{
		{f.dest, f.src, "one", "re-add"},
		{f.src, f.dest, "two", "apply"},
		{f.dest, f.src, "three", "re-add"},
	} {
		put(t, filepath.Join(step.from, "sample"), step.text)
		result, err := f.Run(syncer.Request{Command: "sync", Apply: true})
		if err != nil || len(result.Changes) != 1 || result.Changes[0].Action != step.action ||
			!slices.Equal(result.Applied, []string{"sample"}) || len(result.Unverified) != 0 {
			t.Fatalf("expected a verified %s, got %+v, %v", step.action, result, err)
		}
		expect(t, filepath.Join(step.to, "sample"), step.text)
	}
}
