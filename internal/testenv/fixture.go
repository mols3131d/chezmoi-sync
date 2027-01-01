package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func Put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func Expect(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("unexpected contents for %s: %v", filepath.Base(path), err)
	}
}

func Setup(t *testing.T) (src, dest, conf string) {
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
	src, dest = filepath.Join(root, "src"), filepath.Join(root, "home")
	t.Setenv("HOME", dest)
	t.Setenv("USERPROFILE", dest)
	config := filepath.Join(root, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("APPDATA", filepath.Join(root, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "local"))
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	conf = filepath.Join(config, "chezmoi", "chezmoi.toml")
	Put(t, conf, "")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	return src, dest, conf
}

func OpenRoot(t *testing.T, path string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
