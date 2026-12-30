package syncer

import (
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

func expect(t *testing.T, path, want string) {
	t.Helper()
	testenv.Expect(t, path, want)
}

func setup(t *testing.T) fixture {
	t.Helper()
	src, dest, conf := testenv.Setup(t)
	root := filepath.Dir(dest)
	return fixture{Client{[]string{
		"--config", conf, "--source", src, "--working-tree", src, "--destination", dest,
		"--cache", filepath.Join(root, "cache"), "--persistent-state", filepath.Join(root, "state"),
	}}, src, dest}
}

func (env fixture) baseline(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		put(t, filepath.Join(env.src, path), "original\n")
	}
	if _, err := env.output("apply"); err != nil {
		t.Fatal(err)
	}
}
