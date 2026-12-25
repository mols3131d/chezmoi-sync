// Package syncer plans and checks changes before applying them through chezmoi.
package syncer

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Request selects a command and optional destination paths.
type Request struct {
	Command       string
	Paths         []string
	Apply, DryRun bool
}

func (r Request) valid() bool {
	switch r.Command {
	case "status":
		return !r.Apply && !r.DryRun
	case "update":
		return !r.Apply && !r.DryRun && len(r.Paths) == 0
	case "sync":
		return !(r.Apply && r.DryRun)
	default:
		return false
	}
}

// Report contains file decisions and verified writes, without file contents.
type Report struct {
	Git        *Repository `json:"git"`
	Changes    []Change    `json:"changes"`
	Checked    bool        `json:"checked"`
	Applied    []string    `json:"applied,omitempty"`
	Unverified []string    `json:"unverified,omitempty"`
	Error      string      `json:"error,omitempty"`
}

// Run defaults to a preview for sync requests. A failed write may leave
// previously verified paths in the returned report.
func (c Client) Run(req Request) (Report, error) {
	var result Report
	if !req.valid() {
		return result, errors.New("invalid command or flags, see chezmoi-sync --help")
	}
	cfg, err := c.config()
	if err != nil {
		return result, err
	}
	if req.Apply {
		if err := cfg.openRoots(); err != nil {
			return result, err
		}
		defer cfg.closeRoots()
	}
	result.Git, err = gitStatus(cfg.WorkingTree)
	if err != nil {
		return result, err
	}
	if result.Git != nil && result.Git.Conflicted {
		return result, errors.New("resolve Git conflicts before evaluating the source")
	}
	if req.Command == "update" {
		if cfg.Update.Command != "" {
			return result, errors.New("update requires the default chezmoi update command")
		}
		g := result.Git
		if g == nil || !g.Upstream || g.Dirty || g.Ahead > 0 {
			return result, errors.New("update needs a clean checkout with an upstream and no unpushed commits")
		}
		if _, err := c.output("update", "--apply=false"); err != nil {
			return result, err
		}
		return c.Run(Request{Command: "status"})
	}
	selected := make(map[string]bool)
	for _, path := range req.Paths {
		path = strings.TrimPrefix(filepath.ToSlash(path), "~/")
		if filepath.IsAbs(path) {
			path, err = filepath.Rel(cfg.DestDir, path)
			if err != nil {
				return result, err
			}
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return result, fmt.Errorf("expected a home file: %q", path)
		}
		selected[filepath.ToSlash(filepath.Clean(path))] = true
	}
	result.Changes, err = c.plan(cfg, selected, req.Command == "sync")
	if err != nil || req.Command != "sync" || len(result.Changes) == 0 {
		return result, err
	}
	if g := result.Git; g != nil && g.Behind > 0 {
		return result, errors.New("checkout is behind its cached upstream; update and review first")
	}
	err = c.sync(cfg, req.Apply, &result)
	return result, err
}
