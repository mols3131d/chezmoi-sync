package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only a matching current mapping or a demonstrably missing local source
// authorizes a restore. A renamed or ignored source is not a missing file.
func (c Client) checkRestoreMappings(cfg config, target snapshotManifest) error {
	files, err := c.localManagedFiles(cfg)
	if err != nil {
		return err
	}
	var external map[string]managedFile
	if err := c.decode(&external, "managed", "--path-style=all", "--format=json", "--include=externals"); err != nil {
		return err
	}
	var missing []string
	for path, entry := range target.Entries {
		source := filepath.Join(cfg.WorkingTree, entry.Source.RelPath)
		for p := filepath.FromSlash(path); p != "."; p = filepath.Dir(p) {
			if _, ok := external[filepath.ToSlash(p)]; ok {
				return fmt.Errorf("%q: source mapping changed to external", path)
			}
		}
		if f, ok := files[path]; ok {
			if filepath.Clean(f.SourceAbsolute) != source {
				return fmt.Errorf("%q: source mapping changed", path)
			}
			continue
		}
		if _, err := cfg.checkout.Lstat(filepath.FromSlash(entry.Source.RelPath)); !os.IsNotExist(err) {
			return fmt.Errorf("%q: no longer mapped to a local source", path)
		}
		missing = append(missing, path)
	}
	if len(missing) == 0 {
		return nil
	}

	if err := c.checkSnapshotOverlap(cfg, missing); err != nil {
		return err
	}

	// target-path requires an existing source. Decode a private placeholder
	// under the same effective source-relative name, never the live checkout.
	inventory, err := c.inspectSource()
	if err != nil {
		return err
	}
	if len(inventory.ignore.dynamic) > 0 || inventory.removals {
		return errors.New("cannot confirm deleted source mapping with dynamic ignore or removal rules")
	}
	var all map[string]managedFile
	if err := c.decode(&all, "managed", "--path-style=all", "--format=json", "--exclude=none"); err != nil {
		return err
	}
	root, err := c.sourcePath()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "chezmoi-sync-mapping-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, path := range missing {
		entry := target.Entries[path]
		source := filepath.Join(cfg.WorkingTree, entry.Source.RelPath)
		rel, err := filepath.Rel(root, source)
		if err != nil || !snapshotPath(filepath.ToSlash(rel)) || inventory.inExternalDir(source) {
			return fmt.Errorf("%q: deleted source is outside the local tree", path)
		}
		if _, ok := all[path]; ok {
			return fmt.Errorf("%q: source mapping changed", path)
		}
		for dir := range inventory.externalDirs {
			d, err := filepath.Rel(root, dir)
			if err != nil {
				return err
			}
			prefix := targetDirectory(filepath.ToSlash(d))
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				return fmt.Errorf("%q: external directory", path)
			}
		}
		for p := filepath.FromSlash(path); p != "."; p = filepath.Dir(p) {
			name := filepath.ToSlash(p)
			if inventory.ignore.matchesTarget(name) {
				return fmt.Errorf("%q: external or ignored source", path)
			}
		}
		dummy := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(dummy), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dummy, nil, 0o600); err != nil {
			return err
		}
		mapped, err := c.output("target-path", "--source", tmp, "--working-tree", tmp, "--", dummy)
		if err != nil || filepath.Clean(strings.TrimRight(string(mapped), "\r\n")) != filepath.Join(cfg.DestDir, path) {
			return fmt.Errorf("%q: cannot confirm deleted source mapping", path)
		}
	}
	return nil
}
