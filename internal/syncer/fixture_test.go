package syncer

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/testenv"
)

type fixture struct {
	Client
	src, dest string
}

func put(t *testing.T, path, data string) {
	t.Helper()
	testenv.Put(t, path, data)
}

func setup(t *testing.T) fixture {
	t.Helper()
	src, dest, conf := testenv.Setup(t)
	put(t, conf, fmt.Sprintf("sourceDir = %q\n", filepath.ToSlash(src)))
	env := fixture{src: src, dest: dest}
	cfg, err := env.ReadConfig()
	if err != nil || filepath.Clean(cfg.DestDir) != dest || filepath.Clean(cfg.WorkingTree) != src {
		t.Fatalf("chezmoi paths escaped the test fixture: %+v, %v", cfg, err)
	}
	return env
}

func (env fixture) baseline(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		put(t, filepath.Join(env.src, path), "original\n")
	}
	if err := exec.CommandContext(t.Context(), "chezmoi", "--no-tty", "apply").Run(); err != nil {
		t.Fatal(err)
	}
}
