package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type client struct {
	flags []string
}

// Keep machine-readable output (possibly containing credentials) in memory.
// Never pass child diagnostics or rendered contents through to the terminal.
func (c client) output(args ...string) ([]byte, error) {
	flags := append([]string{"--no-tty", "--no-pager", "--color=false", "--force=false"}, c.flags...)
	data, err := exec.Command("chezmoi", append(flags, args...)...).Output()
	if err != nil {
		return nil, fmt.Errorf("chezmoi %s: %w", args[0], err)
	}
	return data, nil
}

func (c client) decode(out any, args ...string) error {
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
	DestDir, WorkingTree, Mode string
	Git                        struct{ AutoAdd, AutoCommit, AutoPush bool }
	Hooks                      map[string]json.RawMessage
	Update                     struct{ Command string }
}

func (c client) config() (config, error) {
	var cfg config
	if err := c.decode(&cfg, "dump-config", "--format=json"); err != nil {
		return cfg, err
	}
	if !filepath.IsAbs(cfg.DestDir) || !filepath.IsAbs(cfg.WorkingTree) || cfg.Mode != "file" {
		return cfg, errors.New("expected a chezmoi file-mode configuration with absolute paths")
	}
	if cfg.Git.AutoAdd || cfg.Git.AutoCommit || cfg.Git.AutoPush || len(cfg.Hooks) > 0 {
		return cfg, errors.New("chezmoi-sync requires disabled chezmoi git automation and hooks")
	}
	return cfg, nil
}

type repository struct {
	Upstream   bool `json:"upstream"`
	Ahead      int  `json:"ahead"`
	Behind     int  `json:"behind"`
	Dirty      bool `json:"dirty"`
	Conflicted bool `json:"conflicted"`
}

func gitStatus(root string) (*repository, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	data, err := exec.Command("git", "-C", root, "--no-optional-locks", "status", "--porcelain=v2", "--branch", "--ahead-behind", "--untracked-files=normal").Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var g repository
	for line := range strings.Lines(string(data)) {
		switch {
		case strings.HasPrefix(line, "# branch.ab "):
			if _, err := fmt.Sscanf(line, "# branch.ab +%d -%d", &g.Ahead, &g.Behind); err != nil {
				return nil, err
			}
			g.Upstream = true
		case strings.HasPrefix(line, "u "):
			g.Dirty, g.Conflicted = true, true
		case !strings.HasPrefix(line, "# "):
			g.Dirty = true
		}
	}
	return &g, nil
}

func scan(root string, item change, contents []byte) error {
	args := []string{"stdin"}
	if item.Action == capture {
		args[0] = "fs"
	}
	for _, name := range []string{".betterleaks.local.toml", ".betterleaks.toml"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			args = append(args, "--config", name)
			break
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	args = append(args, "--redact", "--validate=false", "--analyze=false", "--no-banner", "--exit-code=42")
	if item.Action == capture {
		args = append(args, "--", item.file.Absolute)
	}
	cmd := exec.Command("betterleaks", args...)
	cmd.Dir = root
	if item.Action != capture {
		cmd.Stdin = bytes.NewReader(contents)
	}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 42 {
			return fmt.Errorf("betterleaks finding in %q, inspect locally with --redact", item.Path)
		}
		return fmt.Errorf("betterleaks failed for %q: %w", item.Path, err)
	}
	return nil
}
