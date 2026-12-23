package syncer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Repository reports the working tree and cached upstream state.
type Repository struct {
	Upstream   bool `json:"upstream"`
	Ahead      int  `json:"ahead"`
	Behind     int  `json:"behind"`
	Dirty      bool `json:"dirty"`
	Conflicted bool `json:"conflicted"`
}

func gitStatus(root string) (*Repository, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	data, err := exec.Command("git", "-C", root, "--no-optional-locks", "status", "--porcelain=v2", "--branch", "--ahead-behind", "--untracked-files=normal").Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	var g Repository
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
