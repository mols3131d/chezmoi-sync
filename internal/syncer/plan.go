package syncer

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

// Change describes a single pending file and its proposed action.
type Change struct {
	Path         string `json:"path"`
	Status       string `json:"status"`
	Action       string `json:"action"`
	Reason       string `json:"reason"`
	file         managedFile
	home, target string
}

func (c Client) plan(cfg config, selected map[string]bool) ([]Change, error) {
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
	changes := []Change{}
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
		item := Change{Path: path, Status: line[:2], file: file, Action: review}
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

func (c Client) inspect(cfg config, item *Change, base entry, known bool) error {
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
	item.Action, item.Reason = item.decision(base, known)
	return nil
}

// MM alone does not distinguish a home edit from a two-sided edit.
func (item Change) decision(base entry, known bool) (action, reason string) {
	switch {
	case !known && item.home == "" && item.Status == " A":
		return deploy, "new in source"
	case !known || base.Type != "file" || len(base.ContentsSHA256) != 64:
		return review, "no usable baseline"
	case item.home == "":
		return review, "deleted at home"
	case item.home == item.target:
		return review, "metadata change"
	case item.home == base.ContentsSHA256 && item.Status == " M":
		return deploy, "source changed"
	case item.target != base.ContentsSHA256:
		return review, "both changed; inspect with chezmoi merge"
	case strings.HasSuffix(item.file.SourceAbsolute, ".tmpl"):
		return review, "home edit of a template; edit the source template"
	case item.Status == "MM":
		return capture, "home changed"
	default:
		return review, "ambiguous status"
	}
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
