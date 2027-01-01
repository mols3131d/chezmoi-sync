// Package syncer decides which files to apply or re-add through chezmoi.
package syncer

import (
	"errors"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

type Client struct{ chezmoi.Client }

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
	case "sync":
		return !(r.Apply && r.DryRun)
	default:
		return false
	}
}

// Report contains file decisions and native command results, without file contents.
type Report struct {
	DestDir    string   `json:"-"`
	Changes    []Change `json:"changes"`
	Checked    bool     `json:"checked"`
	Applied    []string `json:"applied,omitempty"`
	Unverified []string `json:"unverified,omitempty"`
	Failed     []string `json:"failed,omitempty"`
	Skipped    []string `json:"skipped,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// Run defaults to preview. Only an explicitly applied sync runs write commands.
func (c Client) Run(req Request) (Report, error) {
	var result Report
	if !req.valid() {
		return result, errors.New("invalid command or flags, see chezmoi-sync --help")
	}
	cfg, err := c.ReadConfig()
	if err != nil {
		return result, err
	}
	result.DestDir = cfg.DestDir
	selected, err := chezmoi.SelectPaths(cfg.DestDir, req.Paths)
	if err != nil {
		return result, err
	}
	if req.Apply {
		if err := cfg.OpenRoots(); err != nil {
			return result, err
		}
		defer cfg.CloseRoots()
	}
	result.Changes, err = c.plan(cfg, selected, req.Command == "sync")
	if err != nil || req.Command != "sync" || len(result.Changes) == 0 {
		return result, err
	}
	result.Checked = true
	if !req.Apply {
		return result, nil
	}
	err = c.apply(cfg, &result)
	return result, err
}
