package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	capture = "re-add"
	deploy  = "apply"
	review  = "review"
)

type managedFile struct {
	Absolute, SourceAbsolute string
}

type entry struct {
	Type, ContentsSHA256 string
}

type change struct {
	Path         string `json:"path"`
	Status       string `json:"status"`
	Action       string `json:"action"`
	Reason       string `json:"reason"`
	file         managedFile
	home, target string
}

func (c client) plan(cfg config, selected map[string]bool) ([]change, error) {
	var files map[string]managedFile
	if err := c.decode(&files, "managed", "--path-style=all", "--format=json", "--include=files", "--exclude=encrypted,externals"); err != nil {
		return nil, err
	}
	var state map[string]entry
	if err := c.decode(&state, "state", "get-bucket", "--bucket=entryState", "--format=json"); err != nil {
		return nil, err
	}
	raw, err := c.output("status", "--path-style=relative", "--exclude=dirs")
	if err != nil {
		return nil, err
	}
	changes := []change{}
	seen := make(map[string]bool)
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if len(line) < 4 || line[2] != ' ' || !utf8.ValidString(line) || !filepath.IsLocal(line[3:]) {
			return nil, errors.New("unexpected chezmoi status output")
		}
		path := filepath.ToSlash(line[3:])
		if len(selected) > 0 && !selected[path] {
			continue
		}
		if seen[path] {
			return nil, fmt.Errorf("duplicate status for %q", path)
		}
		seen[path] = true
		file := files[path]
		item := change{Path: path, Status: line[:2], file: file, Action: review}
		base, known := state[file.Absolute]
		if err := c.inspect(cfg, &item, base, known); err != nil {
			return nil, fmt.Errorf("%q: %w", path, err)
		}
		changes = append(changes, item)
	}
	for path := range selected {
		if !seen[path] {
			return nil, fmt.Errorf("no pending file change for %q", path)
		}
	}
	return changes, nil
}

func digest(contents []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(contents))
}

// Read only ordinary files. A missing file is distinct from an empty file.
func readFile(path string) ([]byte, string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("expected a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	return data, digest(data), nil
}

func (c client) inspect(cfg config, item *change, base entry, known bool) error {
	f := item.file
	switch {
	case f.Absolute == "":
		item.Reason = "special entry; inspect with chezmoi status"
		return nil
	case filepath.Clean(f.Absolute) != filepath.Join(cfg.DestDir, item.Path):
		return errors.New("inconsistent chezmoi destination")
	case item.Status[1] == 'D':
		item.Reason = "removal"
		return nil
	case item.Status[0] == 'D':
		item.Reason = "deleted at home"
		return nil
	}
	name := filepath.Base(f.SourceAbsolute)
	if strings.HasPrefix(name, "modify_") || strings.HasPrefix(name, "create_") {
		item.Reason = "special source"
		return nil
	}
	if _, err := missingParents(cfg.DestDir, item.Path); err != nil {
		item.Reason = "unsafe or inaccessible parent directory"
		return nil
	}
	if info, err := os.Lstat(f.Absolute); err == nil && !info.Mode().IsRegular() {
		item.Reason = "destination is not a regular file"
		return nil
	}
	_, home, err := readFile(f.Absolute)
	if err != nil {
		return err
	}
	target, err := c.output("cat", "--", f.Absolute)
	if err != nil {
		return err
	}
	item.home, item.target = home, digest(target)
	// MM alone does not distinguish a home edit from a two-sided edit.
	switch {
	case !known && home == "" && item.Status == " A":
		item.Action, item.Reason = deploy, "new in source"
	case !known || base.Type != "file" || len(base.ContentsSHA256) != 64:
		item.Reason = "no usable baseline"
	case home == "":
		item.Reason = "deleted at home"
	case home == item.target:
		item.Reason = "metadata change"
	case home == base.ContentsSHA256 && item.Status == " M":
		item.Action, item.Reason = deploy, "source changed"
	case item.target != base.ContentsSHA256:
		item.Reason = "both changed; inspect with chezmoi merge"
	case strings.HasSuffix(name, ".tmpl"):
		item.Reason = "home edit of a template; edit the source template"
	case item.Status == "MM":
		item.Action, item.Reason = capture, "home changed"
	default:
		item.Reason = "ambiguous status"
	}
	return nil
}

// Return missing directories in creation order, without traversing symlinks.
func missingParents(root, path string) ([]string, error) {
	var missing []string
	dir := filepath.Dir(path)
	if dir == "." {
		return nil, nil
	}
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		root = filepath.Join(root, part)
		info, err := os.Lstat(root)
		if os.IsNotExist(err) {
			missing = append(missing, root)
		} else if err != nil {
			return nil, err
		} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unsafe parent: %q", root)
		}
	}
	return missing, nil
}
