package syncer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

func (c Client) rawBaselines() (map[string]string, error) {
	var raw map[string]json.RawMessage
	if err := c.decode(&raw, "state", "get-bucket", "--bucket=entryState", "--format=json"); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		var buf bytes.Buffer
		if err := json.Compact(&buf, v); err != nil {
			return nil, fmt.Errorf("compact entryState for %q: %w", k, err)
		}
		out[k] = buf.String()
	}
	return out, nil
}

func captureHomeEntry(home *os.Root, relSlash, blobDir string) (fileSnap, error) {
	relOS := filepath.FromSlash(relSlash)
	info, err := home.Lstat(relOS)
	if os.IsNotExist(err) {
		return fileSnap{Kind: "absent"}, nil
	}
	if err != nil {
		return fileSnap{}, fmt.Errorf("%q: %w", relSlash, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := home.Readlink(relOS)
		if err != nil {
			return fileSnap{}, fmt.Errorf("%q: read symlink: %w", relSlash, err)
		}
		hash := digest([]byte(target))
		if err := writeBlob(blobDir, hash, []byte(target)); err != nil {
			return fileSnap{}, fmt.Errorf("%q: %w", relSlash, err)
		}
		return fileSnap{Kind: "symlink", Link: target, SHA256: hash}, nil
	}
	if !info.Mode().IsRegular() {
		return fileSnap{}, fmt.Errorf("%q: unsupported destination entry (%s)", relSlash, info.Mode().Type())
	}
	snap, err := captureRegular(home, relOS, info, blobDir)
	if err != nil {
		return fileSnap{}, fmt.Errorf("%q: %w", relSlash, err)
	}
	return snap, nil
}

func captureSourceEntry(checkout *os.Root, relSlash, srcRelOS, blobDir string) (fileSnap, error) {
	info, err := checkout.Lstat(srcRelOS)
	if err != nil {
		return fileSnap{}, fmt.Errorf("%q: source %q: %w", relSlash, filepath.ToSlash(srcRelOS), err)
	}
	if !info.Mode().IsRegular() {
		return fileSnap{}, fmt.Errorf("%q: source %q is not a regular file", relSlash, filepath.ToSlash(srcRelOS))
	}
	snap, err := captureRegular(checkout, srcRelOS, info, blobDir)
	if err != nil {
		return fileSnap{}, fmt.Errorf("%q: source %q: %w", relSlash, filepath.ToSlash(srcRelOS), err)
	}
	snap.RelPath = filepath.ToSlash(srcRelOS)
	return snap, nil
}

func captureRegular(root *os.Root, name string, before os.FileInfo, blobDir string) (fileSnap, error) {
	f, err := root.Open(name)
	if err != nil {
		return fileSnap{}, err
	}
	defer f.Close()
	held, err := f.Stat()
	if err != nil {
		return fileSnap{}, err
	}
	if !os.SameFile(before, held) || !held.Mode().IsRegular() {
		return fileSnap{}, errChanged
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return fileSnap{}, err
	}
	after, err := root.Lstat(name)
	if err != nil {
		return fileSnap{}, err
	}
	if !os.SameFile(held, after) || held.Mode() != after.Mode() || !held.ModTime().Equal(after.ModTime()) ||
		held.Size() != int64(len(data)) || held.Size() != after.Size() {
		return fileSnap{}, errChanged
	}
	hash := digest(data)
	if err := writeBlob(blobDir, hash, data); err != nil {
		return fileSnap{}, err
	}
	return fileSnap{Kind: "file", Mode: held.Mode().Perm(), SHA256: hash}, nil
}

// Exclude synthetic removals (for instance, a local-only child of exact_)
// and run scripts, which have no managed home file. Ordinary children of
// external_ checkouts are not marked as external by chezmoi managed.
func (c Client) localManagedFiles(cfg config) (map[string]managedFile, error) {
	inventory, err := c.inspectSource()
	if err != nil {
		return nil, err
	}
	var files map[string]managedFile
	if err := c.decode(&files, "managed", "--path-style=all", "--format=json", "--exclude=dirs,externals,remove,scripts"); err != nil {
		return nil, err
	}
	// Deliberately pass no selection. A complete list is required even when
	// a selected path preceded an unreadable create_ entry in the listing.
	if err := c.checkInventory(cfg.DestDir, inventory, files, nil); err != nil {
		return nil, err
	}
	for path, file := range files {
		if inventory.inExternalDir(file.SourceAbsolute) {
			delete(files, path)
			continue
		}
		srcRel, err := filepath.Rel(cfg.WorkingTree, file.SourceAbsolute)
		if err != nil || !snapshotPath(filepath.ToSlash(srcRel)) ||
			!snapshotPath(path) || filepath.Clean(file.Absolute) != filepath.Join(cfg.DestDir, path) {
			return nil, fmt.Errorf("invalid managed mapping for %q", path)
		}
	}
	if err := c.checkSnapshotOverlap(cfg, slices.Sorted(maps.Keys(files))); err != nil {
		return nil, err
	}
	return files, nil
}

// A home entry cannot double as a source or one of its ancestors. Compare
// complete components, both as configured and through root aliases. Never
// follow a managed home link itself: its target is data, not a write path.
func (c Client) checkSnapshotOverlap(cfg config, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	effective, err := c.sourcePath()
	if err != nil {
		return err
	}
	roots := make(map[string]bool)
	for _, root := range []string{cfg.WorkingTree, cfg.SourceDir, effective} {
		resolved, err := resolveSourceRoot(root)
		if err != nil {
			return err
		}
		roots[filepath.Clean(root)] = true
		roots[resolved] = true
	}
	within := func(base, target string) bool {
		rel, err := filepath.Rel(base, target)
		return err == nil && filepath.IsLocal(rel)
	}
	parents := make(map[string]string)
	for _, path := range paths {
		target := filepath.Join(cfg.DestDir, filepath.FromSlash(path))
		dir := filepath.Dir(target)
		if _, ok := parents[dir]; !ok {
			resolved, err := resolveSourceRoot(dir)
			if err != nil {
				return fmt.Errorf("%q: resolve home parent: %w", path, err)
			}
			parents[dir] = resolved
		}
		resolved := filepath.Join(parents[dir], filepath.Base(target))
		for root := range roots {
			if within(root, target) || within(target, root) ||
				(target != resolved && (within(root, resolved) || within(resolved, root))) {
				return fmt.Errorf("%q: home path overlaps the chezmoi source or checkout", path)
			}
		}
	}
	return nil
}

// Capture raw bytes without rendering templates, decrypting source files
// or running modifiers.
func (c Client) captureEnvironment(cfg config, blobDir string) (map[string]snapshotEntry, map[string]dirSnap, error) {
	allFiles, err := c.localManagedFiles(cfg)
	if err != nil {
		return nil, nil, err
	}
	baselines, err := c.rawBaselines()
	if err != nil {
		return nil, nil, err
	}
	entries := make(map[string]snapshotEntry, len(allFiles))
	dirs := make(map[string]dirSnap)
	for _, path := range slices.Sorted(maps.Keys(allFiles)) {
		file := allFiles[path]
		srcRel, err := filepath.Rel(cfg.WorkingTree, file.SourceAbsolute)
		if err != nil || !filepath.IsLocal(srcRel) {
			return nil, nil, fmt.Errorf("%q: source outside working tree", path)
		}
		if _, err := missingParents(cfg.WorkingTree, srcRel); err != nil {
			return nil, nil, fmt.Errorf("%q: %w", path, err)
		}
		if _, err := missingParents(cfg.DestDir, path); err != nil {
			return nil, nil, fmt.Errorf("%q: %w", path, err)
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			dirSlash := filepath.ToSlash(dir)
			if _, seen := dirs[dirSlash]; seen {
				continue
			}
			dirAbs := filepath.Join(cfg.DestDir, dir)
			info, err := os.Lstat(dirAbs)
			key := filepath.ToSlash(dirAbs)
			if os.IsNotExist(err) {
				dirs[dirSlash] = dirSnap{Present: false, Baseline: baselines[key]}
				continue
			}
			if err != nil {
				return nil, nil, fmt.Errorf("%q: %w", path, err)
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return nil, nil, fmt.Errorf("%q: unsafe parent %q", path, dirSlash)
			}
			dirs[dirSlash] = dirSnap{Present: true, Mode: info.Mode().Perm(), Baseline: baselines[key]}
		}
		homeSnap, err := captureHomeEntry(cfg.home, path, blobDir)
		if err != nil {
			return nil, nil, err
		}
		srcSnap, err := captureSourceEntry(cfg.checkout, path, srcRel, blobDir)
		if err != nil {
			return nil, nil, err
		}
		entries[path] = snapshotEntry{
			Path:       path,
			Home:       homeSnap,
			Source:     srcSnap,
			Baseline:   baselines[filepath.ToSlash(file.Absolute)],
			PostHome:   homeSnap,
			PostSource: srcSnap,
		}
	}
	return entries, dirs, nil
}
