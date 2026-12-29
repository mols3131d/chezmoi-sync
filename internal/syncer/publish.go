package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Keep the identity and permissions seen by the plan. Populate missing
// entries only with directories created by this batch.
type parentSnapshot map[string]os.FileInfo

func snapshotParents(root *os.Root, target string, missing map[string]os.FileMode) (parentSnapshot, error) {
	rel, err := filepath.Rel(root.Name(), target)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errChanged
	}
	rootInfo, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	parents := parentSnapshot{root.Name(): rootInfo}
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		path := filepath.Join(root.Name(), dir)
		if _, planned := missing[path]; planned {
			continue
		}
		// Windows path-based Lstat can defer reading the file ID until
		// SameFile runs. Use the root handle to capture it now.
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil, errChanged
		}
		parents[path] = info
	}
	return parents, nil
}

func (p parentSnapshot) matches(path string, info os.FileInfo) bool {
	before := p[path]
	return before != nil && os.SameFile(before, info) && before.Mode() == info.Mode() && sameOwner(before, info)
}

func (p parentSnapshot) check(root *os.Root) error {
	for path := range p {
		stat := os.Lstat
		if path == root.Name() {
			// The configured root may itself be an alias. Check its target.
			stat = os.Stat
		}
		info, err := stat(path)
		if err != nil || !p.matches(path, info) {
			return fmt.Errorf("parent %q: %w", path, errChanged)
		}
	}
	return nil
}

// Resolve each directory through an open handle to its parent. A path
// checked before rendering may now contain a link to a different tree.
func openParent(base *os.Root, parent string, expected parentSnapshot) (*os.Root, error) {
	rel, err := filepath.Rel(base.Name(), parent)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errors.New("parent outside sync root")
	}
	dir, err := base.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	if expected != nil {
		info, err := dir.Stat(".")
		if err != nil || !expected.matches(base.Name(), info) {
			dir.Close()
			return nil, fmt.Errorf("root %q: %w", base.Name(), errChanged)
		}
	}
	if rel == "." {
		return dir, nil
	}
	path := base.Name()
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		before, err := dir.Lstat(part)
		if err != nil || !before.IsDir() {
			dir.Close()
			return nil, errChanged
		}
		child, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		after, err := child.Stat(".")
		if err != nil || !os.SameFile(before, after) || (expected != nil && !expected.matches(path, after)) {
			child.Close()
			return nil, errChanged
		}
		dir = child
	}
	return dir, nil
}

// A read-only descriptor can still change permissions while apply is running.
func checkGuardedOriginal(guard *os.File, before os.FileInfo) error {
	if err := checkWriterGuard(guard); err != nil {
		return err
	}
	current, err := guard.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(current, before) || current.Mode() != before.Mode() || !sameOwner(current, before) {
		return errChanged
	}
	return nil
}
