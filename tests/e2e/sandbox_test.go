package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func executable(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// TestMain owns the binary until all parallel subtests have finished.
var sharedCLI struct {
	once sync.Once
	dir  string
	err  error
}

func buildCLI(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("requires external tools")
	}
	for _, name := range []string{"git", "chezmoi"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Fatalf("install %s or use -short: %v", name, err)
		}
	}
	sharedCLI.once.Do(func() {
		sharedCLI.dir, sharedCLI.err = os.MkdirTemp("", "chezmoi-sync-test-*")
		if sharedCLI.err != nil {
			return
		}
		bin := filepath.Join(sharedCLI.dir, executable("chezmoi-sync"))
		cmd := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", bin, ".")
		cmd.Dir = "../.."
		cancelTree(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			sharedCLI.err = fmt.Errorf("%w\n%s", err, out)
		}
	})
	if sharedCLI.err != nil {
		t.Fatalf("build CLI: %v", sharedCLI.err)
	}
	return filepath.Join(sharedCLI.dir, executable("chezmoi-sync"))
}

type sandbox struct {
	bin, root, home, src string
	env                  []string
}

func newSandbox(t *testing.T, bin string) sandbox {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	s := sandbox{bin: bin, root: root, home: home, env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "USERPROFILE=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		// chezmoi stops looking for a parent .git at HOME. Keep its default
		// source under that boundary even when TMPDIR is inside a checkout.
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
		"XDG_STATE_HOME=" + filepath.Join(root, "state"),
		"APPDATA=" + filepath.Join(root, "roaming"), "LOCALAPPDATA=" + filepath.Join(root, "local"),
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_CEILING_DIRECTORIES=" + root, "GIT_ALLOW_PROTOCOL=file",
	}}
	for _, key := range []string{"SystemRoot", "PATHEXT", "COMSPEC", "TEMP", "TMP", "TMPDIR"} {
		if value, ok := os.LookupEnv(key); ok {
			s.env = append(s.env, key+"="+value)
		}
	}
	// Let chezmoi resolve platform defaults, then verify isolation before any writes.
	var config struct{ DestDir, SourceDir, WorkingTree string }
	raw := s.tool(t, "chezmoi", "dump-config", "--format=json")
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	// chezmoi uses forward slashes in JSON even on Windows.
	src := filepath.Clean(config.SourceDir)
	rel, err := filepath.Rel(root, src)
	if err != nil || !filepath.IsLocal(rel) || rel == "." || src == home ||
		filepath.Clean(config.DestDir) != home || filepath.Clean(config.WorkingTree) != src {
		t.Fatal("chezmoi paths escaped the test sandbox")
	}
	s.src = src
	if err := os.MkdirAll(s.src, 0o700); err != nil {
		t.Fatal(err)
	}
	return s
}

func save(t *testing.T, dir, path, data string) {
	t.Helper()
	file := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkFile(t *testing.T, dir, path, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, path))
	if err != nil || string(data) != want {
		t.Errorf("unexpected contents of %s (%v)", filepath.Join(dir, path), err)
	}
}

func (s sandbox) baseline(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		save(t, s.src, name, "before\n")
	}
	s.tool(t, "chezmoi", "apply")
}

func (s sandbox) entryState(t *testing.T, name string) string {
	t.Helper()
	key := filepath.ToSlash(filepath.Join(s.home, name))
	return s.tool(t, "chezmoi", "state", "get", "--bucket=entryState", "--key="+key)
}

type output struct {
	code           int
	stdout, stderr string
}

func (s sandbox) run(t *testing.T, name string, args ...string) output {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cancelTree(cmd)
	cmd.Dir = s.home
	cmd.Env = s.env
	var out, diag bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &diag
	err := cmd.Run()
	if err != nil && (cmd.ProcessState == nil || !cmd.ProcessState.Exited() || ctx.Err() != nil) {
		t.Fatalf("could not run %s: %v", filepath.Base(name), err)
	}
	return output{cmd.ProcessState.ExitCode(), out.String(), diag.String()}
}

func (s sandbox) tool(t *testing.T, name string, args ...string) string {
	t.Helper()
	result := s.run(t, name, args...)
	if result.code != 0 {
		t.Fatalf("%s %s failed with exit %d", name, args[0], result.code)
	}
	return strings.TrimSpace(result.stdout)
}

func (s sandbox) git(t *testing.T, args ...string) string {
	t.Helper()
	return s.tool(t, "git", append([]string{"-C", s.src}, args...)...)
}

func (s sandbox) initGit(t *testing.T) {
	t.Helper()
	s.git(t, "init", "-b", "shared")
	s.git(t, "config", "user.name", "Fixture")
	s.git(t, "config", "user.email", "fixture@example.invalid")
	s.git(t, "config", "core.autocrlf", "false")
	s.git(t, "add", ".")
	s.git(t, "commit", "-m", "baseline")
}

func (s sandbox) cli(t *testing.T, args ...string) output {
	t.Helper()
	result := s.run(t, s.bin, args...)
	return result
}

// Decode the public wire format independently of syncer's Go structs.
type report struct {
	Changes                              []struct{ Path, Action, Status string }
	Applied, Unverified, Failed, Skipped []string
	Checked                              *bool
	Error                                string
}

func (s sandbox) json(t *testing.T, args ...string) report {
	t.Helper()
	argv := append([]string{args[0], "--json"}, args[1:]...)
	return s.jsonReport(t, argv...)
}

func (s sandbox) jsonReport(t *testing.T, argv ...string) report {
	t.Helper()
	result := s.cli(t, argv...)
	var r report
	if err := json.Unmarshal([]byte(result.stdout), &r); err != nil || result.stderr != "" || r.Checked == nil {
		t.Fatalf("%v: invalid CLI report or unexpected stderr (exit %d, JSON error %v)", argv, result.code, err)
	}
	if result.code != 0 && result.code != 1 || (result.code == 1) != (r.Error != "") {
		t.Fatalf("%v: exit %d inconsistent with error %q", argv, result.code, r.Error)
	}
	return r
}

func (s sandbox) mustStatus(t *testing.T, paths ...string) report {
	t.Helper()
	r := s.json(t, append([]string{"status"}, paths...)...)
	r.expect(t, false, "")
	return r
}

func (r report) expect(t *testing.T, checked bool, failure string, applied ...string) {
	t.Helper()
	got := slices.Clone(r.Applied)
	slices.Sort(got)
	slices.Sort(applied)
	if (failure == "") != (r.Error == "") || !strings.Contains(r.Error, failure) || *r.Checked != checked ||
		!slices.Equal(got, applied) {
		t.Fatalf("want checked=%t error containing %q applied=%v, got %t %q %v", checked, failure, applied, *r.Checked, r.Error, r.Applied)
	}
}

func (r report) plan(t *testing.T, want ...string) {
	t.Helper()
	if r.Changes == nil {
		t.Fatal("changes must be an array, including when empty")
	}
	var got []string
	for _, c := range r.Changes {
		got = append(got, fmt.Sprintf("%s %s", c.Action, c.Path))
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("plan = %q, want %q", got, want)
	}
}

func requireUnix(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix permissions or shell")
	}
}

func wantMissing(t *testing.T, root, name string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
		t.Fatalf("%s should be absent: %v", name, err)
	}
}
