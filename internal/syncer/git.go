package syncer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// A parent Git process (notably a hook) may have exported its own checkout
// and index. Clear Git's repository-local environment for both git and
// chezmoi, including Git commands started indirectly during update.
func repositoryEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(pair string) bool {
		key, _, _ := strings.Cut(pair, "=")
		switch strings.ToUpper(key) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
			"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
			"GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE", "GIT_PREFIX",
			"GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_SHALLOW_FILE":
			return true
		}
		return false
	})
}

func gitStatus(root string) (*Repository, error) {
	if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	cmd := exec.Command("git", "-C", root, "--no-optional-locks", "status", "--porcelain=v2", "--branch", "--ahead-behind", "--untracked-files=normal")
	cmd.Env = repositoryEnv()
	data, err := cmd.Output()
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
