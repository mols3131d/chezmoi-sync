package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Client uses the current chezmoi configuration by default.
type Client struct {
	flags []string
}

// Keep machine-readable output (possibly containing credentials) in memory.
// Never pass child diagnostics or rendered contents through to the terminal.
func (c Client) output(args ...string) ([]byte, error) {
	return c.run(nil, args...)
}

// A writing child can outlive the CLI. Keep the same lock in that process
// until it exits, even when the parent dies without running its defers.
func (c Client) run(lock *os.File, args ...string) ([]byte, error) {
	return c.runInput(lock, nil, args...)
}

func (c Client) runInput(lock *os.File, stdin io.Reader, args ...string) ([]byte, error) {
	flags := append([]string{"--no-tty", "--no-pager", "--color=false", "--force=false"}, c.flags...)
	cmd := exec.Command("chezmoi", append(flags, args...)...)
	cmd.Stdin = stdin
	cmd.Env = repositoryEnv()
	if lock != nil {
		inheritLock(cmd, lock)
	}
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("chezmoi %s: %w", args[0], err)
	}
	return data, nil
}

// execute-template normally walks even ignored source directories to load
// template data. These queries need only the config and built-in parsers.
func (c Client) staticTemplate(template string, data []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "chezmoi-sync-template-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(dir)
	return c.runInput(nil, bytes.NewReader(data), "execute-template", "--source", dir, "--with-stdin", template)
}

func (c Client) decode(out any, args ...string) error {
	data, err := c.output(args...)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, out) != nil {
		return fmt.Errorf("unexpected JSON from chezmoi %s", args[0])
	}
	return nil
}

type config struct {
	DestDir, SourceDir, WorkingTree, Mode string
	Umask                                 os.FileMode
	Git                                   struct{ AutoAdd, AutoCommit, AutoPush bool }
	Hooks                                 map[string]json.RawMessage
	Update                                struct{ Command string }

	// Held from before planning until the last write has been verified.
	home, checkout *os.Root
	journal        *journal
	pending        map[string]bool
	created        map[string]os.FileInfo
}

func (cfg *config) openRoots() error {
	var err error
	cfg.home, err = os.OpenRoot(cfg.DestDir)
	if err != nil {
		return err
	}
	cfg.checkout, err = os.OpenRoot(cfg.WorkingTree)
	if err != nil {
		cfg.home.Close()
	}
	return err
}

func (cfg config) closeRoots() {
	cfg.checkout.Close()
	cfg.home.Close()
}

func (cfg config) checkRoots() error {
	for _, root := range []*os.Root{cfg.home, cfg.checkout} {
		held, err := root.Stat(".")
		if err != nil {
			return err
		}
		current, err := os.Stat(root.Name())
		if err != nil || !os.SameFile(held, current) {
			return errChanged
		}
	}
	if cfg.journal != nil {
		return cfg.journal.check(cfg.home)
	}
	return nil
}

func (c Client) config() (config, error) {
	var cfg config
	if err := c.decode(&cfg, "dump-config", "--format=json"); err != nil {
		return cfg, err
	}
	if !filepath.IsAbs(cfg.DestDir) || !filepath.IsAbs(cfg.SourceDir) || !filepath.IsAbs(cfg.WorkingTree) || cfg.Mode != "file" {
		return cfg, errors.New("expected a chezmoi file-mode configuration with absolute paths")
	}
	if cfg.Git.AutoAdd || cfg.Git.AutoCommit || cfg.Git.AutoPush || len(cfg.Hooks) > 0 {
		return cfg, errors.New("chezmoi-sync requires disabled chezmoi git automation and hooks")
	}
	return cfg, nil
}
