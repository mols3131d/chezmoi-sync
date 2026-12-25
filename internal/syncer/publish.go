package syncer

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Resolve each directory through an open handle to its parent. A path
// checked before rendering may now contain a link to a different tree.
func openParent(base *os.Root, parent string) (*os.Root, error) {
	rel, err := filepath.Rel(base.Name(), parent)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errors.New("parent outside sync root")
	}
	dir, err := base.OpenRoot(".")
	if err != nil || rel == "." {
		return dir, err
	}
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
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
		if err != nil || !os.SameFile(before, after) {
			child.Close()
			return nil, errChanged
		}
		dir = child
	}
	return dir, nil
}

// publish installs only the checked bytes. Rename alone would silently
// overwrite an editor's save between the last check and the replacement.
// Move the existing entry aside, inspect the entry actually moved, and
// use a no-replace link so that a newly created path always wins.
func publish(base *os.Root, path string, data []byte, mode os.FileMode, previous string, previousMode os.FileMode) (written bool, err error) {
	parent, name := filepath.Split(path)
	dir, err := openParent(base, parent)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	stage := ".chezmoi-sync-" + rand.Text()
	if err := dir.Mkdir(stage, 0o700); err != nil {
		return false, err
	}
	defer func() {
		if e := dir.Remove(stage); e != nil && err == nil {
			err = fmt.Errorf("remove staging directory %q: %w", stage, e)
		}
	}()

	next := filepath.Join(stage, "new")
	f, err := dir.OpenFile(next, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	defer func() {
		if e := dir.Remove(next); e != nil {
			err = errors.Join(err, fmt.Errorf("remove staged file: %w", e))
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode.Perm())
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return false, err
	}
	if previous == "" {
		if err := dir.Link(next, name); err != nil {
			return false, fmt.Errorf("create without overwriting: %w", err)
		}
		return true, nil
	}

	// Confirm link support before moving a user's existing file aside.
	probe := filepath.Join(stage, "link")
	if err := dir.Link(next, probe); err != nil {
		return false, fmt.Errorf("sync requires hard links: %w", err)
	}
	if err := dir.Remove(probe); err != nil {
		return false, err
	}
	current, err := dir.Lstat(name)
	if err != nil || !current.Mode().IsRegular() || current.Mode().Perm() != previousMode {
		return false, errChanged
	}
	old := filepath.Join(stage, "original")
	if err := dir.Rename(name, old); err != nil {
		return false, err
	}
	defer func() {
		if !written {
			// Never roll back over a newer file. If a directory arrived
			// during the rename, it cannot be restored by hard link.
			if info, e := dir.Lstat(old); e == nil && info.IsDir() {
				if _, e := dir.Lstat(name); os.IsNotExist(e) && dir.Rename(old, name) == nil {
					return
				}
				err = errors.Join(err, fmt.Errorf("directory retained at %q", filepath.Join(parent, old)))
				return
			}
			if e := dir.Link(old, name); e != nil {
				err = errors.Join(err, fmt.Errorf("original retained at %q: %w", filepath.Join(parent, old), e))
				return
			}
		}
		if e := dir.Remove(old); e != nil {
			err = errors.Join(err, fmt.Errorf("original retained at %q: %w", filepath.Join(parent, old), e))
		}
	}()
	info, err := dir.Lstat(old)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(current, info) || info.Mode().Perm() != previousMode {
		return false, errChanged
	}
	prior, err := dir.ReadFile(old)
	if err != nil {
		return false, err
	}
	if digest(prior) != previous {
		return false, errChanged
	}
	if err := dir.Link(next, name); err != nil {
		return false, fmt.Errorf("replace without overwriting: %w", err)
	}
	return true, nil
}
