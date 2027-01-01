package chezmoi

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// Filter before asking for status. Even a dry run of an ordinary-looking
// modify_ file can run a script. An empty target list would evaluate everything.
func (c Client) SelectedStatus(destDir string, selected map[string]bool) (map[string]ManagedFile, map[string]string, error) {
	creates, err := c.inspectSource(len(selected) == 0)
	if err != nil {
		return nil, nil, err
	}
	var files map[string]ManagedFile
	if err := c.decode(&files, "managed", "--path-style=all", "--format=json", "--exclude=dirs"); err != nil {
		return nil, nil, err
	}
	for path := range selected {
		if _, ok := files[path]; !ok {
			return nil, nil, fmt.Errorf("%w: %q", ErrUnmanaged, path)
		}
	}
	// A blocked create_ target can make managed return a partial list
	// without an error. Only exact selections can proceed with that list.
	for _, file := range files {
		delete(creates, filepath.Clean(file.SourceAbsolute))
	}
	if len(creates) > 0 {
		if err := c.excludeIgnoredCreates(destDir, creates); err != nil {
			return nil, nil, err
		}
	}
	if len(creates) > 0 {
		return nil, nil, errors.New("incomplete managed list: unlisted create_ entries; select paths explicitly")
	}

	statuses := make(map[string]string)
	var targets []string
	size := 0
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if len(selected) > 0 && !selected[path] {
			continue
		}
		file := files[path]
		if isLegacyRecoveryPath(path) {
			return nil, nil, fmt.Errorf("%q is reserved for legacy recovery data", path)
		}
		if !filepath.IsLocal(path) || strings.ContainsAny(path, "\r\n") ||
			filepath.Clean(file.Absolute) != filepath.Join(destDir, path) {
			return nil, nil, fmt.Errorf("invalid managed path %q", path)
		}
		if isSpecialSource(file.SourceAbsolute) {
			statuses[path] = "??"
			continue
		}
		// Bound command lines for large selections on Windows.
		if len(targets) > 0 && size+len(file.Absolute) > 24000 {
			if err := c.readStatus(targets, statuses); err != nil {
				return nil, nil, err
			}
			targets, size = targets[:0], 0
		}
		targets = append(targets, file.Absolute)
		size += len(file.Absolute) + 3
	}
	if len(targets) > 0 {
		if err := c.readStatus(targets, statuses); err != nil {
			return nil, nil, err
		}
	}
	return files, statuses, nil
}

func isSpecialSource(source string) bool {
	name := filepath.Base(source)
	for _, prefix := range []string{"modify_", "create_", "encrypted_", "symlink_", "run_"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (c Client) readStatus(targets []string, statuses map[string]string) error {
	args := []string{"status", "--path-style=relative", "--exclude=dirs,encrypted,externals", "--recursive=false", "--"}
	raw, err := c.output(append(args, targets...)...)
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if len(line) < 4 || line[2] != ' ' || !utf8.ValidString(line) || !filepath.IsLocal(line[3:]) {
			return errors.New("unexpected chezmoi status output")
		}
		path := filepath.ToSlash(line[3:])
		if _, exists := statuses[path]; exists {
			return fmt.Errorf("duplicate status for %q", path)
		}
		statuses[path] = line[:2]
	}
	return nil
}
