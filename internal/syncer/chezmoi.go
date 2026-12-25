package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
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
	flags := append([]string{"--no-tty", "--no-pager", "--color=false", "--force=false"}, c.flags...)
	cmd := exec.Command("chezmoi", append(flags, args...)...)
	cmd.Env = repositoryEnv()
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("chezmoi %s: %w", args[0], err)
	}
	return data, nil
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
	Git                                   struct{ AutoAdd, AutoCommit, AutoPush bool }
	Hooks                                 map[string]json.RawMessage
	Update                                struct{ Command string }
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
