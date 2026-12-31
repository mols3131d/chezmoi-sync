package chezmoi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

var ErrChanged = errors.New("file changed since planning")

// Client uses the current chezmoi configuration by default.
type Client struct{}

// Keep child diagnostics and rendered contents off the terminal.
func (c Client) output(args ...string) ([]byte, error) {
	flags := []string{"--no-tty", "--no-pager", "--color=false", "--force=false"}
	data, err := exec.Command("chezmoi", append(flags, args...)...).Output()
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

type Config struct {
	DestDir, SourceDir, WorkingTree string

	// Held from before planning until the last write has been verified.
	Home, Checkout *os.Root
}

func (cfg *Config) OpenRoots() error {
	var err error
	cfg.Home, err = os.OpenRoot(cfg.DestDir)
	if err != nil {
		return err
	}
	cfg.Checkout, err = os.OpenRoot(cfg.WorkingTree)
	if err != nil {
		cfg.Home.Close()
	}
	return err
}

func (cfg Config) CloseRoots() {
	cfg.Checkout.Close()
	cfg.Home.Close()
}

func (cfg Config) CheckRoots() error {
	for _, root := range []*os.Root{cfg.Home, cfg.Checkout} {
		held, err := root.Stat(".")
		if err != nil {
			return err
		}
		current, err := os.Stat(root.Name())
		if err != nil || !os.SameFile(held, current) {
			return ErrChanged
		}
	}
	return nil
}

func (c Client) ReadConfig() (Config, error) {
	var cfg Config
	if err := c.decode(&cfg, "dump-config", "--format=json"); err != nil {
		return cfg, err
	}
	if !filepath.IsAbs(cfg.DestDir) || !filepath.IsAbs(cfg.SourceDir) || !filepath.IsAbs(cfg.WorkingTree) {
		return cfg, errors.New("expected chezmoi configuration with absolute paths")
	}
	return cfg, nil
}

// Apply updates one managed file and creates only its missing parent directories.
func (c Client) Apply(home, path string) error {
	parents, err := missingParents(home, path)
	if err != nil {
		return err
	}
	include := "--include=files"
	if len(parents) > 0 {
		include = "--include=files,dirs"
	}
	args := []string{"apply", "--recursive=false", "--error-on-conflict", include, "--"}
	args = append(args, parents...)
	_, err = c.output(append(args, filepath.Join(home, path))...)
	return err
}

func (c Client) ReAdd(target string) error {
	_, err := c.output("re-add", "--recursive=false", "--", target)
	return err
}
