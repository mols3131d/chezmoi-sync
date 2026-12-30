package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

var (
	errChanged        = errors.New("file changed since planning")
	errBaseline       = errors.New("cannot confirm the checked baseline")
	errParentBaseline = errors.New("cannot confirm the new parent directory baseline")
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
		if err := c.checkMapping(item); err != nil {
			return fmt.Errorf("%q: %w", item.Path, err)
		}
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
	if !write {
		result.Checked = true
		return nil
	}
	snap, err := c.beginSnapshot(cfg, snapshotWrites(result.Changes))
	if err != nil {
		return fmt.Errorf("pre-sync snapshot: %w", err)
	}
	cfg.journal.snapshot = snap
	result.Checked = true
	paths := make([]string, len(result.Changes))
	for i, item := range result.Changes {
		paths[i] = item.Path
	}
	j := cfg.journal

	var completed []*intent
	var writeErr error
	keep := false
	for i, item := range result.Changes {
		err := j.begin(cfg, item.journalWrite(), paths[:i], paths[i+1:])
		if err == nil {
			err = c.writeFile(cfg, item, result)
		}
		if err != nil {
			keep = len(result.Unverified) > 0
			if !keep {
				result.Failed = []string{item.Path}
				// A displaced original may be the only remaining copy.
				keep = errors.Is(err, errParentBaseline) || (j.current != nil && j.current.checkStage(cfg) != nil)
			}
			result.Skipped = paths[i+1:]
			writeErr = fmt.Errorf("%q: %w; recheck status before retrying", item.Path, err)
			break
		}
		result.Applied = append(result.Applied, item.Path)
		completed = append(completed, j.current)
		j.current = nil
	}

	// A later write can change the rendering of an earlier template. Never
	// reapply it automatically, since the new output has not been scanned.
	verified := result.Applied[:0]
	for i, path := range result.Applied {
		item := result.Changes[i]
		record := completed[i]
		var verifyErr error
		if i != len(result.Changes)-1 {
			verifyErr = c.verifyWrite(item, record.SourceMode)
		}
		verifyErr = errors.Join(verifyErr, item.parents.check(item.writeRoot(cfg)))
		for _, parent := range record.Parents {
			path := filepath.Join(cfg.DestDir, parent)
			verifyErr = errors.Join(verifyErr, c.checkBaseline(path, directoryState(cfg.created[path])))
		}
		if verifyErr != nil {
			result.Unverified = append(result.Unverified, path)
			writeErr = errors.Join(writeErr, fmt.Errorf("%q: final verification failed: %w", path, verifyErr))
		} else {
			verified = append(verified, path)
		}
		// A changed template with a valid baseline can be planned again.
		// A lost baseline could silently reverse direction on a retry.
		uncertain := errors.Is(verifyErr, errBaseline) || errors.Is(verifyErr, errChanged)
		if err := j.finish(record, uncertain, result); err != nil {
			writeErr = errors.Join(writeErr, fmt.Errorf("%q: clear recovery record: %w", path, err))
		}
	}
	result.Applied = verified
	return errors.Join(writeErr, j.finish(j.current, keep, result))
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
	data, err := c.checkedBytes(cfg, item)
	if err != nil {
		return nil, err
	}
	if !textFile(data) {
		return nil, errors.New("automatic sync requires a text file")
	}
	return data, nil
}

func textFile(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}

// Recovery can confirm a manual resolution in any encoding. Only a
// candidate for automatic installation has to pass the text policy.
func (c Client) checkedBytes(cfg config, item Change) ([]byte, error) {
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
	entries, err := c.matchRendering(item, target)
	if err != nil {
		return nil, err
	}
	if item.Action == capture {
		// Capture only a plain file, with no transformation on either side.
		_, sourceHash, err := readFile(f.SourceAbsolute)
		if err != nil || sourceHash != item.target {
			return nil, errors.New("source changed or needs manual editing")
		}
		target = local
	} else if err := c.checkParents(cfg, item, entries); err != nil {
		return nil, err
	}
	return target, nil
}

func (c Client) matchRendering(item Change, target []byte) (map[string]targetEntry, error) {
	entries, err := c.dumpTarget(item)
	if err != nil {
		return nil, err
	}
	file := entries[item.Path]
	// JSON cannot faithfully represent arbitrary file bytes. The raw
	// output of cat and the installed digest are checked separately.
	if file.Type != "file" || file.Perm != item.mode || (textFile(target) && file.Contents != string(target)) {
		return nil, errors.New("inconsistent rendering or file mode; review required")
	}
	return entries, nil
}

func (c Client) checkParents(cfg config, item Change, entries map[string]targetEntry) error {
	var ignored directoryIgnores
	if len(item.unlistedParents) > 0 {
		inventory, err := c.inspectSource()
		if err != nil {
			return err
		}
		ignored = inventory.ignore
	}
	for dir := filepath.Dir(item.Path); dir != "."; dir = filepath.Dir(dir) {
		key := filepath.ToSlash(dir)
		parent, listed := entries[key]
		path := filepath.Join(cfg.DestDir, dir)
		info, err := os.Lstat(path)
		// A static exception can select a file without managing its
		// parents. Reuse only existing private directories absent from
		// both dumps. Never infer a mode for creating a new directory.
		if slices.Contains(item.unlistedParents, key) {
			if listed || err != nil || !ignored.matchesTarget(key) || (item.parents != nil && !item.parents.matches(path, info)) {
				return fmt.Errorf("unconfirmed parent %q; review required", dir)
			}
			parent = targetEntry{Type: "dir", Perm: 0o700}
		}
		if parent.Type != "dir" {
			return fmt.Errorf("unknown parent %q; review required", dir)
		}
		if os.IsNotExist(err) {
			if mode, ok := item.missing[path]; !ok || mode != parent.Perm || cfg.created[path] != nil {
				return fmt.Errorf("parent %q: %w", dir, errChanged)
			}
			continue // apply --dry-run checks for a deleted directory conflict.
		}
		if err != nil {
			return err
		}
		if _, missing := item.missing[path]; missing {
			if created := cfg.created[path]; created == nil || !os.SameFile(created, info) || created.Mode() != info.Mode() {
				return fmt.Errorf("parent %q: %w", dir, errChanged)
			}
		}
		if !info.IsDir() || !sameFileMode(info.Mode().Perm()&parent.Perm, info.Mode().Perm()) {
			return fmt.Errorf("unsafe parent permissions for %q; review required", dir)
		}
	}
	return nil
}

// A live apply can chmod or remove an entry created after the last
// inspection. Only create a missing name and never adjust an existing one.
func (c Client) createParent(cfg config, item Change, parent string) error {
	mode, ok := item.missing[parent]
	if !ok {
		return fmt.Errorf("parent %q: %w", parent, errChanged)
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
	dir, err := openParent(cfg.home, filepath.Dir(parent), item.parents)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(parent)
	perm := mode.Perm() &^ cfg.Umask.Perm()
	if err := dir.Mkdir(name, perm); err != nil {
		return fmt.Errorf("create parent without overwriting: %w", err)
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return errors.Join(errParentBaseline, err)
	}
	if !info.IsDir() || !sameFileMode(info.Mode().Perm()&perm, info.Mode().Perm()) {
		return fmt.Errorf("unexpected parent permissions: %w", errParentBaseline)
	}
	cfg.created[parent] = info
	if snap := cfg.journal.snapshot; snap != nil {
		if err := snap.recordCreated(cfg); err != nil {
			return errors.Join(errParentBaseline, err)
		}
	}
	state := directoryState(info)
	if err := c.recordWrite(cfg, parent, state); err != nil {
		return errors.Join(errParentBaseline, err)
	}
	if err := c.checkBaseline(parent, state); err != nil {
		return errors.Join(errParentBaseline, err)
	}
	return nil
}

func directoryState(info os.FileInfo) entry {
	return entry{Type: "dir", Mode: os.ModeDir | info.Mode().Perm()}
}

func (c Client) writeFile(cfg config, item Change, result *Report) (err error) {
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	if item.Action == deploy {
		// Reuse only parents created by an earlier step in this batch.
		for _, parent := range slices.Sorted(maps.Keys(item.missing)) {
			if cfg.created[parent] == nil {
				if err := c.createParent(cfg, item, parent); err != nil {
					return err
				}
			}
			item.parents[parent] = cfg.created[parent]
		}
	}
	data, err := c.candidate(cfg, item)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "chezmoi-sync-")
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(work); cleanupErr != nil {
			if err == nil {
				// Publication succeeded, but private working copies remain.
				result.Unverified = append(result.Unverified, item.Path)
			}
			err = errors.Join(err, fmt.Errorf("remove private workspace: %w", cleanupErr))
		}
	}()
	r := cfg.journal.current
	mode := item.mode
	before := entry{Type: "file", ContentsSHA256: item.home, Mode: item.homeMode}
	if item.Action == capture {
		mode = r.SourceMode
		before.ContentsSHA256, before.Mode = item.target, item.sourceMode
	}
	path, root := item.writeTarget(), item.writeRoot(cfg)
	applyPath := path
	if runtime.GOOS == "windows" && before.ContentsSHA256 != "" {
		applyPath, err = stageOriginal(work, path, before)
		if err != nil {
			return err
		}
	}
	writer, err := prepareInstallation(work, applyPath, cfg, item, data, mode, before)
	if err != nil {
		return err
	}
	if err := c.recheckInstallation(cfg, item); err != nil {
		return err
	}
	dir, err := openParent(root, filepath.Dir(path), item.parents)
	if err != nil {
		return err
	}
	defer dir.Close()
	guard, err := installGuard(dir, path, before, filepath.Base(r.Stage))
	if err != nil {
		return err
	}
	if guard != nil {
		defer guard.Close()
	}
	if err := item.parents.check(root); err != nil {
		return err
	}
	err = c.installChecked(cfg, item, writer, applyPath, dir, mode, guard)
	if err != nil {
		result.Unverified = append(result.Unverified, item.Path)
	}
	return err
}

// The installation uses a private state database. Record the real baseline
// under the home path, including when the installed file was the source.
func (c Client) recordWrite(cfg config, path string, expected entry) error {
	state, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	key := filepath.ToSlash(path)
	_, err = c.run(cfg.journal.lock, "state", "set", "--bucket=entryState", "--key="+key, "--value="+string(state))
	return err
}

func (c Client) verifyWrite(item Change, sourceMode os.FileMode) error {
	verifyErr := c.verify(item)
	if item.Action == capture {
		info, err := os.Lstat(item.file.SourceAbsolute)
		if err != nil || !info.Mode().IsRegular() || !sameFileMode(info.Mode(), sourceMode) {
			verifyErr = errors.Join(verifyErr, fmt.Errorf("source mode: %w", errChanged))
		}
	}
	return errors.Join(verifyErr, c.checkBaseline(item.file.Absolute, item.expected()))
}

func (c Client) checkBaseline(path string, expected entry) error {
	var stored entry
	if err := c.decode(&stored, "state", "get", "--bucket=entryState", "--key="+filepath.ToSlash(path)); err != nil {
		return errors.Join(errBaseline, err)
	}
	if stored != expected {
		return errBaseline
	}
	return nil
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
	// Templates can render differently for verify than for the commands
	// used to build the plan. Check the same outputs against the live file.
	if item.Action == deploy {
		target, err := c.output("cat", "--", item.file.Absolute)
		if err != nil {
			return err
		}
		if digest(target) != hash {
			return errors.New("rendering no longer matches the checked file")
		}
		if _, err := c.matchRendering(item, target); err != nil {
			return err
		}
		if strings.HasSuffix(item.file.SourceAbsolute, ".tmpl") {
			pending := make(map[string]string)
			if err := c.readStatus([]string{item.file.Absolute}, pending); err != nil {
				return err
			}
			if len(pending) != 0 {
				return errors.New("template still has pending changes")
			}
		}
	}
	return nil
}

func snapshotWrites(changes []Change) []snapshotWrite {
	writes := make([]snapshotWrite, len(changes))
	for i, item := range changes {
		writes[i] = snapshotWrite{
			path: item.Path, sourcePath: item.file.SourceAbsolute,
			action: item.Action, digest: item.expected().ContentsSHA256,
		}
	}
	return writes
}

func (item Change) journalWrite() journalWrite {
	return journalWrite{
		path: item.Path, sourcePath: item.file.SourceAbsolute, action: item.Action,
		previous: item.base, expected: item.expected(),
		sourceMode: item.sourceMode, missingParents: item.missing,
	}
}

func (item Change) expected() entry {
	hash := item.target
	if item.Action == capture {
		hash = item.home
	}
	return entry{Type: "file", Mode: item.mode, ContentsSHA256: hash}
}
