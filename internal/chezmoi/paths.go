package chezmoi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrUnmanaged = errors.New("expected a managed home file")

// Do not let sync write over backups left by older versions.
func isLegacyRecoveryPath(path string) bool {
	top, _, _ := strings.Cut(filepath.ToSlash(path), "/")
	return strings.EqualFold(top, ".chezmoi-sync")
}

func SelectPaths(home string, paths []string) (map[string]bool, error) {
	selected := make(map[string]bool)
	for _, path := range paths {
		path = strings.TrimPrefix(filepath.ToSlash(path), "~/")
		if filepath.IsAbs(path) {
			var err error
			path, err = filepath.Rel(home, path)
			if err != nil {
				return nil, err
			}
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return nil, fmt.Errorf("expected a home file: %q", path)
		}
		selected[filepath.ToSlash(filepath.Clean(path))] = true
	}
	return selected, nil
}

// missingParents returns missing directories in creation order, without traversing symlinks.
func missingParents(root, path string) ([]string, error) {
	var missing []string
	dir := filepath.Dir(path)
	if dir == "." {
		return nil, nil
	}
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if os.IsNotExist(err) {
			missing = append(missing, root)
		} else if err != nil {
			return nil, err
		} else if !info.IsDir() {
			return nil, fmt.Errorf("unsafe parent: %q", root)
		}
	}
	return missing, nil
}

// A new .chezmoiroot can select different source files with identical
// contents and modes. Do not write through a changed mapping.
func (c Client) CheckMapping(file ManagedFile) error {
	source, err := c.output("source-path", "--", file.Absolute)
	if err != nil {
		return err
	}
	if filepath.Clean(strings.TrimRight(string(source), "\r\n")) != filepath.Clean(file.SourceAbsolute) {
		return fmt.Errorf("source mapping changed: %w", ErrChanged)
	}
	return nil
}
