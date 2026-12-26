package syncer

import (
	"errors"
	"fmt"
	"io"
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

// publishStaged installs only the checked bytes. Rename alone would silently
// overwrite an editor's save between the last check and the replacement.
// The caller supplies the unique staging directory name recorded for recovery.
func publishStaged(base *os.Root, parents parentSnapshot, path string, data []byte, mode os.FileMode,
	previous string, previousMode os.FileMode, stage string,
) (written bool, err error) {
	parent, name := filepath.Split(path)
	dir, err := openParent(base, parent, parents)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	if err := dir.Mkdir(stage, 0o700); err != nil {
		return false, err
	}
	defer func() {
		if e := dir.Remove(stage); e != nil {
			err = errors.Join(err, fmt.Errorf("remove staging directory %q: %w", filepath.Join(parent, stage), e))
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
	if err == nil {
		err = checkFileMetadata(f)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return false, err
	}
	if previous == "" {
		if err := parents.check(base); err != nil {
			return false, err
		}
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

	// A writer can keep using a displaced file even after its last name
	// disappears. Guard the original through its restoration or removal.
	guard, err := openGuardedFile(dir, name)
	if err != nil {
		return false, fmt.Errorf("cannot guard against concurrent writes: %w", err)
	}
	defer guard.Close()
	guarded, err := guard.Stat()
	if err != nil {
		return false, err
	}
	if !os.SameFile(current, guarded) || guarded.Mode().Perm() != previousMode {
		return false, errChanged
	}
	if err := checkReplacementOwner(dir, next, guarded); err != nil {
		return false, err
	}
	if err := checkWriterGuard(guard); err != nil {
		return false, err
	}
	old := displacedFile{
		dir: dir, guard: guard, name: name, original: filepath.Join(stage, "original"), mode: previousMode, before: guarded,
	}
	if err := dir.Rename(name, old.original); err != nil {
		return false, err
	}
	defer func() {
		if e := old.finish(written); e != nil {
			err = errors.Join(err, fmt.Errorf("original retained at %q: %w", filepath.Join(parent, old.original), e))
		}
	}()
	if err := old.check(); err != nil {
		return false, err
	}
	prior, err := io.ReadAll(guard)
	if err != nil {
		return false, err
	}
	if digest(prior) != previous {
		return false, errChanged
	}
	if err := parents.check(base); err != nil {
		return false, err
	}
	if err := old.install(next); err != nil {
		return false, err
	}
	return true, nil
}

type displacedFile struct {
	dir            *os.Root
	guard          *os.File
	name, original string
	mode           os.FileMode
	before         os.FileInfo
}

// A read-only descriptor can still change permissions on Linux. Check the
// open file and its staged name again after reading and before unlinking.
func (old displacedFile) check() error {
	moved, err := old.dir.Lstat(old.original)
	if err != nil {
		return err
	}
	held, err := old.guard.Stat()
	if err != nil {
		return err
	}
	if !moved.Mode().IsRegular() || !os.SameFile(held, moved) ||
		!sameOwner(old.before, held) || !sameOwner(old.before, moved) ||
		held.Mode().Perm() != old.mode || moved.Mode().Perm() != old.mode {
		return errChanged
	}
	return checkWriterGuard(old.guard)
}

func (old displacedFile) install(next string) error {
	if err := old.check(); err != nil {
		return err
	}
	if err := old.dir.Link(next, old.name); err != nil {
		return fmt.Errorf("replace without overwriting: %w", err)
	}
	return nil
}

func (old displacedFile) finish(written bool) error {
	if written {
		// Keep both files if the original changed during publication.
		if err := old.check(); err != nil {
			return err
		}
	} else if err := old.dir.Link(old.original, old.name); err != nil {
		// Never roll back over a new entry. A displaced directory also
		// stays in staging because it cannot be restored by hard link.
		return err
	}
	return old.dir.Remove(old.original)
}
