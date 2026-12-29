package syncer

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	Type           string      `json:"type"`
	ContentsSHA256 string      `json:"contentsSHA256,omitempty"`
	Mode           os.FileMode `json:"mode"`
}

type targetEntry struct {
	Type, Contents string
	Perm           os.FileMode
}

func (c Client) dumpTarget(item Change) (map[string]targetEntry, error) {
	var targets map[string]targetEntry
	err := c.decode(&targets, "dump", "--format=json", "--recursive=false", "--parent-dirs", "--", item.file.Absolute)
	return targets, err
}

// Windows chezmoi, like os.Chmod, checks only a file's read-only attribute.
func sameFileMode(a, b os.FileMode) bool {
	if runtime.GOOS == "windows" {
		return a&0o200 == b&0o200
	}
	return a.Perm() == b.Perm()
}

// Change describes a single pending file and its proposed action.
type Change struct {
	Path   string `json:"path"`
	Status string `json:"status"`
	Action string `json:"action"`
	Reason string `json:"reason"`

	Review ReviewInfo `json:"-"`

	file                       managedFile
	base                       *entry
	missing                    map[string]os.FileMode
	unlistedParents            []string
	parents                    parentSnapshot
	home, target               string
	mode, homeMode, sourceMode os.FileMode
}

func (item Change) writeTarget() string {
	if item.Action == capture {
		return item.file.SourceAbsolute
	}
	return item.file.Absolute
}

func (item Change) writeRoot(cfg config) *os.Root {
	if item.Action == capture {
		return cfg.checkout
	}
	return cfg.home
}

func (c Client) plan(cfg config, selected map[string]bool, requireChanges bool) ([]Change, error) {
	files, statuses, err := c.selectedStatus(cfg, selected)
	if err != nil {
		return nil, err
	}
	if requireChanges {
		for path := range selected {
			if _, ok := statuses[path]; !ok {
				return nil, fmt.Errorf("no pending file change for %q", path)
			}
		}
	}
	state, err := c.baselines()
	if err != nil {
		return nil, err
	}
	changes := make([]Change, 0, len(statuses))
	for _, path := range slices.Sorted(maps.Keys(statuses)) {
		file, managed := files[path]
		if !managed || (len(selected) > 0 && !selected[path]) {
			return nil, fmt.Errorf("unexpected status for %q", path)
		}
		item := Change{Path: path, Status: statuses[path], file: file, Action: review}
		if cfg.pending[path] {
			item.Reason = "unfinished sync; inspect with recover"
			changes = append(changes, item)
			continue
		}
		base, known := state[filepath.ToSlash(file.Absolute)]
		if known {
			item.base = &base
		}
		if err := c.inspect(cfg, &item, base, known); err != nil {
			return nil, fmt.Errorf("%q: %w", path, err)
		}
		changes = append(changes, item)
	}
	return changes, nil
}

func (c Client) baselines() (map[string]entry, error) {
	var state map[string]entry
	err := c.decode(&state, "state", "get-bucket", "--bucket=entryState", "--format=json")
	return state, err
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
	case item.Status == "??":
		item.Reason = "special entry; not evaluated automatically"
		return nil
	case f.Absolute == "" || item.Status[1] == 'R':
		item.Reason = "special entry; review with chezmoi"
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
	if strings.HasPrefix(name, "modify_") || strings.HasPrefix(name, "create_") || strings.HasPrefix(name, "symlink_") {
		item.Reason = "special source"
		return nil
	}
	missing, err := missingParents(cfg.DestDir, item.Path)
	if err != nil {
		item.Reason = "unsafe or inaccessible parent directory"
		return nil
	}
	if info, err := os.Lstat(f.Absolute); err == nil {
		if !info.Mode().IsRegular() {
			item.Reason = "destination is not a regular file"
			return nil
		}
		item.homeMode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	source, err := os.Lstat(f.SourceAbsolute)
	if err != nil {
		return err
	}
	if !source.Mode().IsRegular() {
		item.Reason = "source is not a regular file"
		return nil
	}
	item.sourceMode = source.Mode().Perm()
	contents, home, err := readFile(f.Absolute)
	if err != nil {
		return err
	}
	target, err := c.output("cat", "--", f.Absolute)
	if err != nil {
		return err
	}
	dump, err := c.dumpTarget(*item)
	if err != nil {
		return err
	}
	if dump[item.Path].Type != "file" {
		item.Reason = "expected an ordinary file target"
		return nil
	}
	item.mode = dump[item.Path].Perm
	for dir := filepath.Dir(item.Path); dir != "."; dir = filepath.Dir(dir) {
		key := filepath.ToSlash(dir)
		if _, ok := dump[key]; !ok {
			item.unlistedParents = append(item.unlistedParents, key)
		}
	}
	if len(missing) > 0 {
		item.missing = make(map[string]os.FileMode, len(missing))
		for _, parent := range missing {
			rel, err := filepath.Rel(cfg.DestDir, parent)
			if err != nil {
				return err
			}
			if dir := dump[filepath.ToSlash(rel)]; dir.Type == "dir" {
				item.missing[parent] = dir.Perm
			}
		}
	}
	item.home, item.target = home, digest(target)
	item.Action, item.Reason = item.decision(base, known)
	if item.Review.Kind == UnconfirmedTemplate {
		item.Review = c.templateReview(cfg, *item, dump[item.Path], target)
	}
	// Without the empty_ attribute chezmoi interprets a whitespace-only
	// source as an instruction to remove the destination. Renaming the
	// source is outside a single checked file replacement.
	if item.Action == capture && len(bytes.TrimSpace(contents)) == 0 {
		attrs := strings.TrimPrefix(strings.TrimPrefix(name, "private_"), "readonly_")
		if !strings.HasPrefix(attrs, "empty_") {
			item.Action, item.Reason = review, "empty home edit needs an empty_ source"
		}
	}
	if item.Action != review && home != "" {
		if err := checkReplacementMetadata(item.writeTarget()); err != nil {
			item.Action, item.Reason = review, err.Error()
		}
	}
	if item.Action != review {
		item.parents, err = snapshotParents(item.writeRoot(cfg), item.writeTarget(), item.missing)
		if err != nil {
			item.Action, item.Reason = review, "unsafe or inaccessible write parent"
		}
	}
	return nil
}

// MM alone does not distinguish a home edit from a two-sided edit.
func (item *Change) decision(base entry, known bool) (action, reason string) {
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
		item.Review.Kind = BothChanged
		return review, "both changed; inspect with chezmoi merge"
	case strings.HasSuffix(item.file.SourceAbsolute, ".tmpl"):
		item.Review.Kind = UnconfirmedTemplate
		if !sameFileMode(item.mode, base.Mode) || !sameFileMode(item.homeMode, base.Mode) {
			item.Review.Kind = TemplatePermissions
		}
		return review, "home edit of a template; edit the source template"
	case !sameFileMode(item.homeMode, base.Mode) || !sameFileMode(item.mode, base.Mode):
		return review, "home edit with permission changes"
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
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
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
