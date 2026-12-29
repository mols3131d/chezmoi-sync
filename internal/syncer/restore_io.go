package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// Publish through a retained parent handle. Never chmod through an old link,
// including on Windows where a read-only file can prevent replacement.
func writeFileAtomic(dir *os.Root, name string, data []byte, mode os.FileMode) error {
	old, err := dir.Lstat(name)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if old != nil && !old.Mode().IsRegular() && old.Mode()&os.ModeSymlink == 0 {
		return errChanged
	}
	tok, err := shortToken()
	if err != nil {
		return err
	}
	tmp := ".chezmoi-sync-tmp-" + tok
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode.Perm())
	}
	if err == nil {
		err = checkFileMetadata(f)
	}
	if err == nil && old != nil && old.Mode().IsRegular() {
		err = checkReplacementOwner(dir, tmp, old)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return withWritableTarget(dir, name, old, func() error { return dir.Rename(tmp, name) })
}

func withWritableTarget(dir *os.Root, name string, old os.FileInfo, change func() error) error {
	if runtime.GOOS != "windows" || old == nil || !old.Mode().IsRegular() || old.Mode()&0o200 != 0 {
		return change()
	}
	if err := dir.Chmod(name, 0o600); err != nil {
		return err
	}
	if err := change(); err != nil {
		if cur, statErr := dir.Lstat(name); statErr == nil && os.SameFile(cur, old) {
			return errors.Join(err, dir.Chmod(name, old.Mode().Perm()))
		}
		return err
	}
	return nil
}

// Restore only the previewed entry. Preserve raw symlink text without following it.
func restoreFile(root *os.Root, parents parentSnapshot, path, blobDir string, live, want fileSnap) error {
	rel := filepath.FromSlash(path)
	abs := filepath.Join(root.Name(), rel)
	dir, err := openParent(root, filepath.Dir(abs), parents)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(rel)
	cur, err := captureHomeEntry(dir, name, "")
	if err != nil {
		return err
	}
	if !cur.equal(live) {
		return errChanged
	}
	if want.Kind == "file" {
		data, err := readVerifiedBlob(blobDir, want.SHA256)
		if err != nil {
			return err
		}
		return writeFileAtomic(dir, name, data, want.Mode)
	}
	old, err := dir.Lstat(name)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if want.Kind == "absent" {
		return withWritableTarget(dir, name, old, func() error { return dir.Remove(name) })
	}
	if want.Kind != "symlink" {
		return fmt.Errorf("unexpected snapshot entry %q", want.Kind)
	}
	tok, err := shortToken()
	if err != nil {
		return err
	}
	tmp := ".chezmoi-sync-link-" + tok
	if err := dir.Symlink(want.Link, tmp); err != nil {
		return err
	}
	defer dir.Remove(tmp)
	return withWritableTarget(dir, name, old, func() error { return dir.Rename(tmp, name) })
}

func (c Client) restoreBaseline(cfg config, absPath, baseline string) error {
	key := filepath.ToSlash(absPath)
	if baseline == "" {
		_, err := c.run(cfg.journal.lock, "state", "delete", "--bucket=entryState", "--key="+key)
		return err
	}
	_, err := c.run(cfg.journal.lock, "state", "set", "--bucket=entryState", "--key="+key, "--value="+baseline)
	return err
}

func restoreDirectory(cfg config, parents parentSnapshot, path string, want dirSnap, create bool) error {
	rel := filepath.FromSlash(path)
	abs := filepath.Join(cfg.DestDir, rel)
	dir, err := openParent(cfg.home, filepath.Dir(abs), parents)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(rel)
	if create {
		if err := dir.Mkdir(name, 0o700); err != nil {
			return err
		}
		if err := dir.Chmod(name, want.Mode.Perm()); err != nil {
			return err
		}
		info, err := dir.Lstat(name)
		if err != nil {
			return err
		}
		if !info.IsDir() || !sameFileMode(info.Mode(), want.Mode) {
			return errChanged
		}
		parents[abs] = info
		return nil
	}
	info, err := dir.Lstat(name)
	if err != nil || !info.IsDir() || !parents.matches(abs, info) {
		return errChanged
	}
	// Only a parent created by that write may be pruned. A later unmanaged
	// child keeps the directory alive even after every tracked file is gone.
	if err := dir.Remove(name); err != nil {
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
			return nil
		}
		return err
	}
	delete(parents, abs)
	return nil
}
