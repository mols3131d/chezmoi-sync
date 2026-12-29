package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// RestoreAction describes a change to a managed path or its directory baseline.
type RestoreAction struct {
	Path      string `json:"path"`
	Home      string `json:"home,omitempty"`
	Source    string `json:"source,omitempty"`
	Baseline  string `json:"baseline,omitempty"`
	LaterEdit bool   `json:"later_edit,omitempty"`
}

type restorePlan struct {
	actions    []RestoreAction
	laterEdits []string
	live       snapshotManifest
	parents    parentSnapshot
	stamp      previewStamp
}

func resolveRestoreTarget(cfg config, selector string) (loadedSnapshot, bool, error) {
	var target loadedSnapshot
	if cfg.journal == nil || cfg.journal.dir == nil {
		return target, false, errors.New("no pre-sync snapshots available")
	}
	if err := cfg.checkRoots(); err != nil {
		return target, false, err
	}
	stateRoot := filepath.Join(cfg.DestDir, stateDir)
	activePath := filepath.Join(stateRoot, activeDir)
	_, err := os.Lstat(activePath)
	hasActive := err == nil
	if err != nil && !os.IsNotExist(err) {
		return target, false, err
	}
	var active snapshotManifest
	if hasActive {
		active, err = readManifest(activePath)
		if err != nil {
			return target, false, err
		}
		if active.ID != activeDir || active.Status != snapStatusInProgress || active.HomeRoot != cfg.DestDir || active.Checkout != cfg.WorkingTree {
			return target, false, errors.New("invalid active restore bundle or mismatched roots")
		}
		if err := verifyManifestBlobs(activePath, active); err != nil {
			return target, false, fmt.Errorf("verify active bundle: %w", err)
		}
	}
	if selector == activeDir {
		if !hasActive {
			return target, false, errors.New("no active interrupted restore bundle")
		}
		return loadedSnapshot{dir: activePath, manifest: active}, true, nil
	}
	snaps, err := loadSnapshots(stateRoot)
	if err != nil {
		return target, false, err
	}
	index := 0
	for _, s := range snaps {
		m := s.manifest
		if m.Status == snapStatusInProgress && selector != m.ID {
			return target, false, fmt.Errorf("unfinished sync; preview restore of %s first", m.ID)
		}
		if m.Status == snapStatusComplete {
			index++
		}
		if m.ID == selector || (m.Status == snapStatusComplete && index <= maxRetainedSnapshots && selector == strconv.Itoa(index)) {
			target = s
		}
	}
	if target.dir == "" {
		return target, false, fmt.Errorf("unknown snapshot %q", selector)
	}
	m := target.manifest
	if hasActive && active.RestoreTarget != m.ID {
		return target, false, fmt.Errorf("interrupted restore; preview %q or active before retrying", active.RestoreTarget)
	}
	if m.HomeRoot != cfg.DestDir || m.Checkout != cfg.WorkingTree {
		return target, false, errors.New("snapshot roots differ from the active chezmoi configuration")
	}
	if err := verifyManifestBlobs(target.dir, m); err != nil {
		return target, false, fmt.Errorf("verify snapshot %q: %w", m.ID, err)
	}
	return target, hasActive, nil
}

func inspectLiveSource(checkout *os.Root, relSlash, srcRelOS, blobDir string) (fileSnap, error) {
	_, err := checkout.Lstat(srcRelOS)
	if os.IsNotExist(err) {
		return fileSnap{Kind: "absent", RelPath: filepath.ToSlash(srcRelOS)}, nil
	}
	if err != nil {
		return fileSnap{}, fmt.Errorf("%q: source %q: %w", relSlash, srcRelOS, err)
	}
	return captureSourceEntry(checkout, relSlash, srcRelOS, blobDir)
}

func diffSnapAction(live, want fileSnap) string {
	switch {
	case live.equal(want):
		return ""
	case live.Kind == "absent":
		return "create"
	case want.Kind == "absent":
		return "remove"
	default:
		return "replace"
	}
}

func baselineAction(live, want string) string {
	switch {
	case live == want:
		return ""
	case want == "":
		return "delete"
	default:
		return "set"
	}
}

func (p *restorePlan) add(action RestoreAction) {
	if action.Home == "" && action.Source == "" && action.Baseline == "" {
		return
	}
	if action.LaterEdit {
		p.laterEdits = append(p.laterEdits, action.Path)
	}
	p.actions = append(p.actions, action)
}

// An unrelated edit can already be present when a sync finishes or
// is reconciled manually. Matching the recorded post-state alone does
// not mean this operation wrote those bytes.
func overwrittenEdit(target snapshotManifest, want, live snapshotEntry, action RestoreAction) bool {
	later := func(direction string, actual, post fileSnap) bool {
		if target.ID == activeDir {
			return !actual.equal(post)
		}
		if want.PlannedAction != direction || actual.Kind != "file" || actual.SHA256 != want.PlannedSHA256 {
			return true
		}
		return target.Status != snapStatusInProgress && !actual.equal(post)
	}
	return action.Home != "" && later(deploy, live.Home, want.PostHome) ||
		action.Source != "" && later(capture, live.Source, want.PostSource)
}

func (c Client) buildRestorePlan(cfg config, target snapshotManifest, blobDir string) (restorePlan, error) {
	var p restorePlan
	if err := cfg.checkRoots(); err != nil {
		return p, err
	}
	if err := c.checkRestoreMappings(cfg, target); err != nil {
		return p, err
	}
	baselines, err := c.rawBaselines()
	if err != nil {
		return p, err
	}
	p.live = snapshotManifest{
		Version: snapshotVersion, ID: activeDir, Status: snapStatusInProgress, RestoreTarget: target.ID,
		HomeRoot: cfg.DestDir, Checkout: cfg.WorkingTree, Paths: target.Paths,
		Entries: make(map[string]snapshotEntry, len(target.Entries)), Dirs: make(map[string]dirSnap, len(target.Dirs)),
	}
	p.parents = make(parentSnapshot)
	for _, root := range []*os.Root{cfg.home, cfg.checkout} {
		info, err := root.Stat(".")
		if err != nil {
			return p, err
		}
		p.parents[root.Name()] = info
	}
	for _, path := range slices.Sorted(maps.Keys(target.Dirs)) {
		want := target.Dirs[path]
		abs := filepath.Join(cfg.DestDir, path)
		live := dirSnap{Baseline: baselines[filepath.ToSlash(abs)]}
		action := RestoreAction{Path: path, Baseline: baselineAction(live.Baseline, want.Baseline)}
		info, err := cfg.home.Lstat(filepath.FromSlash(path))
		switch {
		case os.IsNotExist(err):
			if want.Present {
				action.Home = "mkdir"
				live.Created = true
			}
		case err != nil:
			return p, err
		case !info.IsDir():
			return p, fmt.Errorf("unsafe restore parent %q", path)
		default:
			live.Present = true
			live.Mode = info.Mode().Perm()
			p.parents[abs] = info
			if want.Created && want.CreatedID == restoreParentID(info) {
				action.Home = "rmdir-if-empty"
			}
		}
		p.live.Dirs[path] = live
		p.add(action)
	}

	var writes []Change
	for _, path := range slices.Sorted(maps.Keys(target.Entries)) {
		want := target.Entries[path]
		homeAbs := filepath.Join(cfg.DestDir, path)
		srcAbs := filepath.Join(cfg.WorkingTree, want.Source.RelPath)
		// Never create a missing source checkout tree.
		parents, err := snapshotParents(cfg.checkout, srcAbs, nil)
		if err != nil {
			return p, fmt.Errorf("%q: source parent: %w", path, err)
		}
		maps.Copy(p.parents, parents)
		home, err := captureHomeEntry(cfg.home, path, blobDir)
		if err != nil {
			return p, err
		}
		source, err := inspectLiveSource(cfg.checkout, path, filepath.FromSlash(want.Source.RelPath), blobDir)
		if err != nil {
			return p, err
		}
		live := snapshotEntry{
			Path: path, Home: home, Source: source, Baseline: baselines[filepath.ToSlash(homeAbs)],
			PostHome: want.Home, PostSource: want.Source,
		}
		p.live.Entries[path] = live
		action := RestoreAction{
			Path: path, Home: diffSnapAction(home, want.Home), Source: diffSnapAction(source, want.Source),
			Baseline: baselineAction(live.Baseline, want.Baseline),
		}
		action.LaterEdit = overwrittenEdit(target, want, live, action)
		p.add(action)
		file := managedFile{Absolute: homeAbs, SourceAbsolute: srcAbs}
		if action.Home != "" {
			if home.Kind == "file" {
				if err := checkReplacementMetadata(homeAbs); err != nil {
					return p, fmt.Errorf("%q: %w", path, err)
				}
			}
			writes = append(writes, Change{Path: path, Action: deploy, file: file})
		}
		if action.Source != "" {
			if source.Kind == "file" {
				if err := checkReplacementMetadata(srcAbs); err != nil {
					return p, fmt.Errorf("%q: %w", path, err)
				}
			}
			writes = append(writes, Change{Path: path, Action: capture, file: file})
		}
	}
	// A denied late parent must stop the entire restore before touching
	// an earlier path. Missing parents themselves have a planned mkdir.
	for _, a := range p.actions {
		if a.Home != "" {
			// Use the same slash-relative keys as the inventory. On Windows
			// root.Name() can retain chezmoi's forward slashes while Join
			// returns a native path. The root is always open and verified.
			parent := filepath.ToSlash(filepath.Dir(a.Path))
			if parent == "." || p.live.Dirs[parent].Present {
				if err := checkRestoreAccess(filepath.Join(cfg.DestDir, parent), a.Home); err != nil {
					return p, fmt.Errorf("%q: home parent: %w", a.Path, err)
				}
			} else {
				// openParent opens the new directory for reading. Its
				// owner also needs write and search access to add a child.
				d := target.Dirs[parent]
				if !d.Present || (runtime.GOOS != "windows" && d.Mode.Perm()&0o700 != 0o700) {
					return p, fmt.Errorf("%q: cannot create entry under planned parent %q with mode %04o", a.Path, parent, d.Mode.Perm())
				}
			}
		}
		if a.Source != "" {
			dir := filepath.Dir(filepath.Join(cfg.WorkingTree, target.Entries[a.Path].Source.RelPath))
			if err := checkRestoreAccess(dir, a.Source); err != nil {
				return p, fmt.Errorf("%q: source parent: %w", a.Path, err)
			}
		}
	}
	if len(writes) > 0 {
		if err := c.checkConfigTargets(writes); err != nil {
			return p, err
		}
	}

	// Hash the actual restore target as well as all live inputs. A preview
	// cannot authorize a different manifest, even with the same ID.
	ids := make(map[string]string, len(p.parents))
	for path, info := range p.parents {
		ids[path] = restoreParentID(info)
	}
	input, err := json.Marshal(struct {
		Target, Live snapshotManifest
		Parents      map[string]string
	}{target, p.live, ids})
	if err != nil {
		return p, err
	}
	p.stamp = previewStamp{SnapshotID: target.ID, Digest: digest(input)}
	return p, cfg.checkRoots()
}

func savePreviewStamp(j *journal, stamp previewStamp) error {
	data, err := json.Marshal(stamp)
	if err != nil {
		return err
	}
	return writeFileAtomic(j.dir, previewFile, data, 0o600)
}

func checkPreviewStamp(j *journal, want previewStamp) error {
	const again = "run restore preview again before applying"
	info, err := j.dir.Lstat(previewFile)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("missing restore preview; " + again)
	}
	data, err := j.dir.ReadFile(previewFile)
	if err != nil {
		return err
	}
	var got previewStamp
	if err := json.Unmarshal(data, &got); err != nil || got != want {
		return errors.New("snapshot or files changed after restore preview; " + again)
	}
	return nil
}

func (c Client) saveActiveBundle(cfg config, target snapshotManifest, stamp previewStamp) error {
	tok, err := shortToken()
	if err != nil {
		return err
	}
	tmp := filepath.Join(snapshotsDir, "tmp-"+tok)
	j := cfg.journal
	if err := j.dir.Mkdir(tmp, 0o700); err != nil {
		return err
	}
	defer j.dir.RemoveAll(tmp)
	if err := j.dir.Mkdir(filepath.Join(tmp, blobsDir), 0o700); err != nil {
		return err
	}
	dir := filepath.Join(j.dir.Name(), tmp)
	p, err := c.buildRestorePlan(cfg, target, filepath.Join(dir, blobsDir))
	if err != nil {
		return err
	}
	if p.stamp != stamp {
		return errChanged
	}
	m := p.live
	m.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := verifyManifestBlobs(dir, m); err != nil {
		return err
	}
	if err := writeManifestAtomic(dir, m); err != nil {
		return err
	}
	if err := j.dir.Rename(tmp, activeDir); err != nil {
		return err
	}
	return syncDir(j.dir)
}

func (c Client) restore(cfg config, selector string, apply, force bool, result *Report) error {
	target, hasActive, err := resolveRestoreTarget(cfg, selector)
	if err != nil {
		return err
	}
	m := target.manifest
	result.RestoreID = m.ID
	p, err := c.buildRestorePlan(cfg, m, "")
	if err != nil {
		return err
	}
	result.Restore = p.actions
	result.LaterEdits = p.laterEdits
	if !apply {
		if err := savePreviewStamp(cfg.journal, p.stamp); err != nil {
			return fmt.Errorf("save restore preview: %w", err)
		}
		result.Checked = true
		return nil
	}
	if err := checkPreviewStamp(cfg.journal, p.stamp); err != nil {
		return err
	}
	result.Checked = true
	if len(p.laterEdits) > 0 && !force {
		return fmt.Errorf("restore would overwrite later edits (%s); review preview and pass --force with --apply to confirm", strings.Join(p.laterEdits, ", "))
	}
	if !hasActive {
		if err := c.saveActiveBundle(cfg, m, p.stamp); err != nil {
			return fmt.Errorf("prepare active restore bundle: %w", err)
		}
	}
	// Recheck the complete input set after staging and before any live writes.
	reloaded, active, err := resolveRestoreTarget(cfg, selector)
	if err != nil {
		return err
	}
	if !active {
		return errors.New("missing active restore bundle")
	}
	checked, err := c.buildRestorePlan(cfg, reloaded.manifest, "")
	if err != nil {
		return err
	}
	if checked.stamp != p.stamp {
		return fmt.Errorf("files changed before restore began: %w", errChanged)
	}
	if err := c.applyRestore(cfg, target, checked); err != nil {
		return err
	}
	final, err := c.buildRestorePlan(cfg, m, "")
	if err != nil {
		return fmt.Errorf("verify restore: %w", err)
	}
	for _, a := range final.actions {
		// A created directory containing unmanaged children is preserved.
		if a.Home == "rmdir-if-empty" && a.Baseline == "" {
			children, err := os.ReadDir(filepath.Join(cfg.DestDir, a.Path))
			if err != nil {
				return err
			}
			if len(children) > 0 {
				continue
			}
		}
		return fmt.Errorf("verify %q: state mismatch after restore", a.Path)
	}
	for _, a := range p.actions {
		result.Restored = append(result.Restored, a.Path)
	}
	j := cfg.journal
	if err := j.dir.Remove(previewFile); err != nil {
		return err
	}
	// Retire the active bundle first. Interruption between retirements
	// leaves a verified, retryable sync checkpoint and no partial bundle.
	rewind := m.Status == snapStatusInProgress && m.ID != activeDir
	if rewind {
		if err := j.clearRestored(m.ID); err != nil {
			return err
		}
	}
	tok, err := shortToken()
	if err != nil {
		return err
	}
	retired := filepath.Join(snapshotsDir, "tmp-"+tok)
	if err := j.dir.Rename(activeDir, retired); err != nil {
		return err
	}
	if err := syncDir(j.dir); err != nil {
		return err
	}
	if err := j.dir.RemoveAll(retired); err != nil {
		return err
	}
	if rewind {
		return target.handle().discard()
	}
	return nil
}

func (c Client) applyRestore(cfg config, target loadedSnapshot, p restorePlan) error {
	m := target.manifest
	blobs := filepath.Join(target.dir, blobsDir)
	for _, a := range p.actions {
		if err := cfg.checkRoots(); err != nil {
			return err
		}
		if a.Home == "mkdir" {
			if err := restoreDirectory(cfg, p.parents, a.Path, m.Dirs[a.Path], true); err != nil {
				return fmt.Errorf("create parent %q: %w", a.Path, err)
			}
			// Record only parents actually created. An interruption in the gap
			// before this update leaves the directory in place on rollback.
			if m.ID != activeDir {
				bundle := filepath.Join(cfg.DestDir, stateDir, activeDir)
				active, err := readManifest(bundle)
				if err != nil {
					return err
				}
				d := active.Dirs[a.Path]
				if d.Created {
					d.CreatedID = restoreParentID(p.parents[filepath.Join(cfg.DestDir, a.Path)])
					active.Dirs[a.Path] = d
					if err := writeManifestAtomic(bundle, active); err != nil {
						return err
					}
				}
			}
			continue
		}
		want, isFile := m.Entries[a.Path]
		if !isFile {
			continue
		}
		live := p.live.Entries[a.Path]
		if a.Source != "" {
			if err := restoreFile(cfg.checkout, p.parents, want.Source.RelPath, blobs, live.Source, want.Source); err != nil {
				return fmt.Errorf("%q: restore source: %w", a.Path, err)
			}
		}
		if a.Home != "" {
			if err := restoreFile(cfg.home, p.parents, a.Path, blobs, live.Home, want.Home); err != nil {
				return fmt.Errorf("%q: restore home: %w", a.Path, err)
			}
		}
		if a.Baseline != "" {
			if err := c.restoreBaseline(cfg, filepath.Join(cfg.DestDir, a.Path), want.Baseline); err != nil {
				return fmt.Errorf("%q: restore baseline: %w", a.Path, err)
			}
		}
	}
	for _, a := range slices.Backward(p.actions) {
		d, isDir := m.Dirs[a.Path]
		if !isDir {
			continue
		}
		if err := cfg.checkRoots(); err != nil {
			return err
		}
		if a.Home == "rmdir-if-empty" {
			if err := restoreDirectory(cfg, p.parents, a.Path, d, false); err != nil {
				return fmt.Errorf("remove parent %q: %w", a.Path, err)
			}
		}
		if a.Baseline != "" {
			if err := c.restoreBaseline(cfg, filepath.Join(cfg.DestDir, a.Path), d.Baseline); err != nil {
				return fmt.Errorf("%q: restore parent baseline: %w", a.Path, err)
			}
		}
	}
	return nil
}
