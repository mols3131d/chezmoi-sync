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

var (
	errChanged  = errors.New("file changed since planning")
	errBaseline = errors.New("cannot confirm the checked baseline")
)

func (c Client) sync(cfg config, write bool, result *Report) error {
	for _, item := range result.Changes {
		if item.Action == review {
			return errors.New("review required; resolve or select individual safe paths")
		}
	}
	if err := c.checkConfigTargets(result.Changes); err != nil {
		return err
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
	paths := make([]string, len(result.Changes))
	for i, item := range result.Changes {
		paths[i] = item.Path
	}
	j := cfg.journal
	var completed []*intent
	var writeErr error
	keep := false
	for i, item := range result.Changes {
		err := j.begin(cfg, item, paths[:i], paths[i+1:])
		if err == nil {
			err = c.writeFile(cfg, item, result)
		}
		if err != nil {
			keep = len(result.Unverified) > 0
			if !keep {
				result.Failed = []string{item.Path}
				// A displaced original may be the only remaining copy.
				keep = j.current != nil && j.current.checkStage(cfg) != nil
			}
			result.Skipped = paths[i+1:]
			writeErr = fmt.Errorf("%q: %w; recheck status before retrying", item.Path, err)
			break
		}
		result.Applied = append(result.Applied, item.Path)
		completed = append(completed, j.current)
	}

	// A later write can change the rendering of an earlier template. Never
	// reapply it automatically, since the new output has not been scanned.
	verified := result.Applied[:0]
	for i, path := range result.Applied {
		item := result.Changes[i]
		if i != len(result.Changes)-1 {
			if err := c.verifyWrite(item); err != nil {
				result.Unverified = append(result.Unverified, path)
				writeErr = errors.Join(writeErr, fmt.Errorf("%q: final verification failed: %w", path, err))
				// A changed template with a valid baseline can be planned
				// again. A lost baseline could silently reverse direction.
				// Protect that path independently of the last batch step.
				if errors.Is(err, errBaseline) || errors.Is(err, errChanged) {
					extra := journal{dir: j.dir}
					if err := extra.save(completed[i]); err != nil {
						writeErr = errors.Join(writeErr, fmt.Errorf("%q: saving recovery record: %w", path, err))
					}
					result.Recovery = append(result.Recovery, completed[i].Recovery)
				}
				continue
			}
		}
		verified = append(verified, path)
	}
	result.Applied = verified
	if j.current != nil {
		if !keep {
			writeErr = errors.Join(writeErr, j.clear())
		}
		if j.current != nil {
			result.Recovery = append(result.Recovery, j.current.Recovery)
		}
	}
	return writeErr
}

// The active config can be a symlink into either tree. Check the actual
// write target before preflight and again after rendering each file.
func (c Client) checkConfigTargets(items []Change) error {
	raw, err := c.output("execute-template", "{{ .chezmoi.configFile }}")
	if err != nil {
		return err
	}
	active := string(raw)
	if !filepath.IsAbs(active) {
		return errors.New("cannot identify the active chezmoi configuration")
	}
	configInfo, err := os.Stat(active)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if os.IsNotExist(err) {
		if _, linkErr := os.Lstat(active); !os.IsNotExist(linkErr) {
			return errors.New("cannot resolve the active chezmoi configuration")
		}
	}
	for _, item := range items {
		path := item.file.Absolute
		if item.Action == capture {
			path = item.file.SourceAbsolute
		}
		match := strings.EqualFold(filepath.Clean(path), filepath.Clean(active)) || (item.Action == deploy && isConfigFile(active, path))
		if !match && configInfo != nil {
			info, err := os.Stat(path)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			match = info != nil && os.SameFile(configInfo, info)
		}
		if match {
			return fmt.Errorf("%q: review required for changes to the chezmoi config", item.Path)
		}
	}
	return nil
}

func isConfigFile(active, path string) bool {
	active, path = filepath.Clean(active), filepath.Clean(path)
	// Another supported extension can take precedence on the next lookup.
	switch strings.ToLower(filepath.Base(path)) {
	case "chezmoi.json", "chezmoi.jsonc", "chezmoi.yaml", "chezmoi.yml", "chezmoi.toml":
		// A new file in another XDG config directory can also take precedence.
		return strings.EqualFold(filepath.Dir(active), filepath.Dir(path)) ||
			strings.EqualFold(filepath.Base(filepath.Dir(path)), "chezmoi")
	}
	return false
}

// A new .chezmoiroot can select different source files with identical
// contents and modes. Only the original path was checked by Betterleaks.
func (c Client) checkMapping(item Change) error {
	source, err := c.output("source-path", "--", item.file.Absolute)
	if err != nil {
		return err
	}
	if filepath.Clean(strings.TrimRight(string(source), "\r\n")) != filepath.Clean(item.file.SourceAbsolute) {
		return fmt.Errorf("source mapping changed: %w", errChanged)
	}
	return nil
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
			if err := c.checkMapping(item); err != nil {
				return err
			}
			if _, err := c.run(cfg.journal.lock, "apply", "--include=dirs", "--recursive=false", "--error-on-conflict", "--", parent); err != nil {
				return err
			}
		}
	}
	data, err := c.candidate(cfg, item)
	if err != nil {
		return err
	}
	if err := c.checkConfigTargets([]Change{item}); err != nil {
		return err
	}
	if err := c.checkMapping(item); err != nil {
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
	r := cfg.journal.current
	written, err := publishStaged(root, path, data, mode, previous, previousMode, filepath.Base(r.Stage))
	if written {
		if err == nil {
			err = cfg.checkRoots()
		}
		if err == nil {
			err = c.recordWrite(cfg, item, r.Expected)
		}
		if err == nil {
			err = c.verifyWrite(item)
		}
		if err != nil {
			result.Unverified = append(result.Unverified, item.Path)
		}
	}
	return err
}

// Using apply or re-add for the live file would reread the input after
// scanning. Record the same entryState as a normal chezmoi file write.
func (c Client) recordWrite(cfg config, item Change, expected entry) error {
	state, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	key := filepath.ToSlash(item.file.Absolute)
	_, err = c.run(cfg.journal.lock, "state", "set", "--bucket=entryState", "--key="+key, "--value="+string(state))
	return err
}

func (c Client) verifyWrite(item Change) error {
	verifyErr := c.verify(item)
	var stored entry
	if err := c.decode(&stored, "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(item.file.Absolute)); err != nil {
		return errors.Join(verifyErr, errBaseline, err)
	}
	if stored != item.expected() {
		return errors.Join(verifyErr, errBaseline)
	}
	return verifyErr
}

func (c Client) verify(item Change) error {
	if _, err := c.output("verify", "--exclude=none", "--recursive=false", "--", item.file.Absolute); err != nil {
		return err
	}
	// Two matching files can both have changed since inspection.
	_, hash, err := readFile(item.file.Absolute)
	if err != nil {
		return err
	}
	info, err := os.Lstat(item.file.Absolute)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !sameFileMode(info.Mode().Perm(), item.mode) || hash != item.expected().ContentsSHA256 {
		return errChanged
	}
	return nil
}

func (item Change) expected() entry {
	hash := item.target
	if item.Action == capture {
		hash = item.home
	}
	return entry{Type: "file", Mode: item.mode, ContentsSHA256: hash}
}
