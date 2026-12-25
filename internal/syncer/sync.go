package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var errChanged = errors.New("file changed since planning")

func (c Client) sync(cfg config, write bool, result *Report) error {
	for _, item := range result.Changes {
		if item.Action == review {
			return errors.New("review required; resolve or select individual safe paths")
		}
	}
	// Do not deploy a configuration that changes the meaning (including
	// hooks and Git automation) of subsequent chezmoi invocations.
	active, err := c.output("execute-template", "{{ .chezmoi.configFile }}")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(string(active)) {
		return errors.New("cannot identify the active chezmoi configuration")
	}
	for _, item := range result.Changes {
		if item.Action == deploy && isConfigFile(string(active), item.file.Absolute) {
			return fmt.Errorf("%q: review required for changes to the chezmoi config", item.Path)
		}
	}
	// Finish every check before the first write, including on a dry run.
	for _, item := range result.Changes {
		data, err := c.candidate(cfg, item)
		if err != nil {
			return fmt.Errorf("%q: %w", item.Path, err)
		}
		if err := scan(cfg.WorkingTree, item, data); err != nil {
			return err
		}
		if item.Action == deploy {
			_, err = c.output("apply", "--dry-run", "--error-on-conflict", "--recursive=false", "--parent-dirs", "--include=files,dirs", "--", item.file.Absolute)
		} else {
			_, err = c.output("re-add", "--dry-run", "--recursive=false", "--", item.file.Absolute)
		}
		if err != nil {
			return fmt.Errorf("%q: %w", item.Path, err)
		}
	}
	result.Checked = true
	if !write {
		return nil
	}
	var writeErr error
	for _, item := range result.Changes {
		if err := c.writeFile(cfg, item, result); err != nil {
			writeErr = fmt.Errorf("%q: %w; recheck status before retrying", item.Path, err)
			break
		}
		result.Applied = append(result.Applied, item.Path)
	}

	// A later write can change the rendering of an earlier template. Never
	// reapply it automatically, since the new output has not been scanned.
	verified := result.Applied[:0]
	for i, path := range result.Applied {
		item := result.Changes[i]
		if i != len(result.Changes)-1 {
			if err := c.verify(item); err != nil {
				result.Unverified = append(result.Unverified, path)
				writeErr = errors.Join(writeErr, fmt.Errorf("%q: final verification failed: %w", path, err))
				continue
			}
		}
		verified = append(verified, path)
	}
	result.Applied = verified
	return writeErr
}

func isConfigFile(active, path string) bool {
	active, path = filepath.Clean(active), filepath.Clean(path)
	if strings.EqualFold(active, path) {
		return true
	}
	// Another supported extension can take precedence on the next lookup.
	switch strings.ToLower(filepath.Base(path)) {
	case "chezmoi.json", "chezmoi.jsonc", "chezmoi.yaml", "chezmoi.yml", "chezmoi.toml":
		// A new file in another XDG config directory can also take precedence.
		return strings.EqualFold(filepath.Dir(active), filepath.Dir(path)) ||
			strings.EqualFold(filepath.Base(filepath.Dir(path)), "chezmoi")
	}
	return false
}

// Revalidate both sides, modes, and parent protection. Rendered contents
// must still have exactly the digest checked by the preflight scan.
func (c Client) candidate(cfg config, item Change) ([]byte, error) {
	f := item.file
	if _, err := missingParents(cfg.DestDir, item.Path); err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(cfg.WorkingTree, f.SourceAbsolute)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, errors.New("source outside working tree")
	}
	if _, err := missingParents(cfg.WorkingTree, rel); err != nil {
		return nil, err
	}
	local, hash, err := readFile(f.Absolute)
	if err != nil {
		return nil, err
	}
	if hash != item.home {
		return nil, errChanged
	}
	if hash != "" {
		info, err := os.Lstat(f.Absolute)
		if err != nil || info.Mode().Perm() != item.homeMode {
			return nil, errChanged
		}
	}
	info, err := os.Lstat(f.SourceAbsolute)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != item.sourceMode {
		return nil, errChanged
	}
	target, err := c.output("cat", "--", f.Absolute)
	if err != nil {
		return nil, err
	}
	if digest(target) != item.target {
		return nil, errChanged
	}
	entries, err := c.dumpTarget(item)
	if err != nil {
		return nil, err
	}
	file := entries[item.Path]
	if file.Type != "file" || file.Perm != item.mode || file.Contents != string(target) {
		return nil, errors.New("inconsistent rendering or file mode; review required")
	}
	if item.Action == capture {
		// Capture only a plain file, with no transformation on either side.
		_, sourceHash, err := readFile(f.SourceAbsolute)
		if err != nil || sourceHash != item.target {
			return nil, errors.New("source changed or needs manual editing")
		}
		target = local
	} else if err := checkParents(cfg.DestDir, item.Path, entries); err != nil {
		return nil, err
	}
	if !utf8.Valid(target) || bytes.IndexByte(target, 0) >= 0 {
		return nil, errors.New("automatic sync requires a text file")
	}
	return target, nil
}

func checkParents(root, path string, entries map[string]targetEntry) error {
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		parent := entries[filepath.ToSlash(dir)]
		if parent.Type != "dir" {
			return fmt.Errorf("unknown parent %q; review required", dir)
		}
		info, err := os.Lstat(filepath.Join(root, dir))
		if os.IsNotExist(err) {
			continue // apply --dry-run checks for a deleted directory conflict.
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || !sameFileMode(info.Mode().Perm()&parent.Perm, info.Mode().Perm()) {
			return fmt.Errorf("unsafe parent permissions for %q; review required", dir)
		}
	}
	return nil
}

func (c Client) writeFile(cfg config, item Change, result *Report) error {
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	if item.Action == deploy {
		parents, err := missingParents(cfg.DestDir, item.Path)
		if err != nil {
			return err
		}
		for _, parent := range parents {
			if _, err := c.output("apply", "--include=dirs", "--recursive=false", "--error-on-conflict", "--", parent); err != nil {
				return err
			}
		}
	}
	data, err := c.candidate(cfg, item)
	if err != nil {
		return err
	}
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	root, path := cfg.home, item.file.Absolute
	mode, previous, previousMode := item.mode, item.home, item.homeMode
	if item.Action == capture {
		root, path = cfg.checkout, item.file.SourceAbsolute
		mode, previous, previousMode = item.sourceMode, item.target, item.sourceMode
	}
	written, err := publish(root, path, data, mode, previous, previousMode)
	if written {
		if err == nil {
			err = cfg.checkRoots()
		}
		if err == nil {
			err = c.recordWrite(item, data)
		}
		if err == nil {
			err = c.verify(item)
		}
		if err != nil {
			result.Unverified = append(result.Unverified, item.Path)
		}
	}
	return err
}

// Using apply or re-add for the live file would reread the input after
// scanning. Record the same entryState as a normal chezmoi file write.
func (c Client) recordWrite(item Change, data []byte) error {
	state, err := json.Marshal(entry{Type: "file", Mode: item.mode, ContentsSHA256: digest(data)})
	if err != nil {
		return err
	}
	_, err = c.output("state", "set", "--bucket=entryState", "--key="+filepath.ToSlash(item.file.Absolute), "--value="+string(state))
	return err
}

func (c Client) verify(item Change) error {
	_, err := c.output("verify", "--exclude=none", "--recursive=false", "--", item.file.Absolute)
	return err
}
