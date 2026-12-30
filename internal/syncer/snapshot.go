package syncer

import (
	"cmp"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	snapshotsDir         = "snapshots"
	activeDir            = "active"
	previewFile          = "preview.json"
	manifestFile         = "manifest.json"
	blobsDir             = "blobs"
	snapshotVersion      = 2
	defaultSnapshotLimit = 3
	snapshotLimitFile    = "snapshot-retention"

	snapStatusInProgress = "in_progress"
	snapStatusComplete   = "complete"
)

// SnapshotInfo summarizes one retained pre-sync snapshot or active bundle.
type SnapshotInfo struct {
	Index     int      `json:"index"`
	ID        string   `json:"id"`
	CreatedAt string   `json:"created_at"`
	Status    string   `json:"status"`
	Paths     []string `json:"paths,omitempty"`
	Entries   int      `json:"entries"`
}

type fileSnap struct {
	Kind    string      `json:"kind"` // "absent", "file", or "symlink"
	Mode    os.FileMode `json:"mode,omitempty"`
	SHA256  string      `json:"sha256,omitempty"`
	Link    string      `json:"-"` // Rehydrated from the verified link-target blob.
	RelPath string      `json:"rel_path,omitempty"`
}

func (a fileSnap) equal(b fileSnap) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case "absent":
		return true
	case "symlink":
		return a.SHA256 == b.SHA256
	case "file":
		return a.SHA256 == b.SHA256 && sameFileMode(a.Mode, b.Mode)
	default:
		return false
	}
}

type dirSnap struct {
	CreatedID string      `json:"created_id,omitempty"`
	Created   bool        `json:"created,omitempty"`
	Present   bool        `json:"present"`
	Mode      os.FileMode `json:"mode,omitempty"`
	Baseline  string      `json:"baseline,omitempty"`
}

type snapshotEntry struct {
	Path          string   `json:"path"`
	Home          fileSnap `json:"home"`
	Source        fileSnap `json:"source"`
	Baseline      string   `json:"baseline,omitempty"`
	PostHome      fileSnap `json:"post_home"`
	PostSource    fileSnap `json:"post_source"`
	PlannedAction string   `json:"planned_action,omitempty"`
	PlannedSHA256 string   `json:"planned_sha256,omitempty"`
}

type snapshotManifest struct {
	RestoreTarget string                   `json:"restore_target,omitempty"`
	Version       int                      `json:"version"`
	ID            string                   `json:"id"`
	Seq           uint64                   `json:"seq"`
	CreatedAt     string                   `json:"created_at"`
	Status        string                   `json:"status"`
	HomeRoot      string                   `json:"home_root"`
	Checkout      string                   `json:"checkout"`
	Paths         []string                 `json:"paths,omitempty"`
	Entries       map[string]snapshotEntry `json:"entries"`
	Dirs          map[string]dirSnap       `json:"dirs,omitempty"`
}

type previewStamp struct {
	SnapshotID string `json:"snapshot_id"`
	Digest     string `json:"digest"`
}

type snapshotHandle struct {
	stateRoot string
	dir       string
	manifest  snapshotManifest
}

func readSnapshotLimit(dir *os.Root) (int, error) {
	info, err := dir.Lstat(snapshotLimitFile)
	if errors.Is(err, os.ErrNotExist) {
		return defaultSnapshotLimit, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > 64 {
		return 0, fmt.Errorf("%s/%s must be a regular file of at most 64 bytes", stateDir, snapshotLimitFile)
	}
	data, err := dir.ReadFile(snapshotLimitFile)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 31)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%s/%s must contain a decimal integer from 1 to 2147483647", stateDir, snapshotLimitFile)
	}
	return int(n), nil
}

type loadedSnapshot struct {
	index    int // Newest complete snapshot is 1. Interrupted writes have no position.
	dir      string
	manifest snapshotManifest
}

func (s loadedSnapshot) handle() *snapshotHandle {
	return &snapshotHandle{stateRoot: filepath.Dir(filepath.Dir(s.dir)), dir: s.dir, manifest: s.manifest}
}

func loadSnapshots(stateRoot string) ([]loadedSnapshot, error) {
	sRoot := filepath.Join(stateRoot, snapshotsDir)
	if err := checkPrivate(sRoot, true); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	dirEntries, err := os.ReadDir(sRoot)
	if err != nil {
		return nil, err
	}
	var out []loadedSnapshot
	for _, d := range dirEntries {
		name := d.Name()
		if strings.HasPrefix(name, "tmp-") {
			continue
		}
		if !strings.HasPrefix(name, "snap-") {
			return nil, fmt.Errorf("unexpected entry %q in snapshots directory", name)
		}
		full := filepath.Join(sRoot, name)
		m, err := readManifest(full)
		if err != nil {
			return nil, err
		}
		if m.Seq == 0 || !strings.HasPrefix(name, fmt.Sprintf("snap-%06d-", m.Seq)) {
			return nil, fmt.Errorf("invalid sequence in snapshot %q", name)
		}
		out = append(out, loadedSnapshot{dir: full, manifest: m})
	}
	slices.SortFunc(out, func(a, b loadedSnapshot) int { return cmp.Compare(b.manifest.Seq, a.manifest.Seq) })
	completed := 0
	for i := range out {
		if out[i].manifest.Status == snapStatusComplete {
			completed++
			out[i].index = completed
		}
		if i > 0 && out[i-1].manifest.Seq == out[i].manifest.Seq {
			return nil, errors.New("duplicate snapshot sequence")
		}
	}
	return out, nil
}

func inspectSnapshots(cfg config) ([]SnapshotInfo, string, error) {
	if cfg.journal == nil || cfg.journal.dir == nil {
		return nil, "", nil
	}
	if err := cfg.journal.check(cfg.home); err != nil {
		return nil, "", err
	}
	stateRoot := filepath.Join(cfg.DestDir, stateDir)
	snaps, err := loadSnapshots(stateRoot)
	if err != nil {
		return nil, "", err
	}
	var infos []SnapshotInfo
	var interrupted string
	for _, s := range snaps {
		if s.index > cfg.journal.snapshotLimit {
			continue
		}
		infos = append(infos, SnapshotInfo{
			Index:     s.index,
			ID:        s.manifest.ID,
			CreatedAt: s.manifest.CreatedAt,
			Status:    s.manifest.Status,
			Paths:     s.manifest.Paths,
			Entries:   len(s.manifest.Entries),
		})
		if s.manifest.Status == snapStatusInProgress && interrupted == "" {
			interrupted = fmt.Sprintf(
				"interrupted sync; preview with 'chezmoi-sync restore %[1]s' and rewind with 'chezmoi-sync restore --apply %[1]s'",
				s.manifest.ID,
			)
		}
	}
	activePath := filepath.Join(stateRoot, activeDir)
	if _, err := os.Lstat(activePath); err == nil {
		m, mErr := readManifest(activePath)
		if mErr != nil {
			return infos, "", fmt.Errorf("interrupted restore bundle is unreadable: %w", mErr)
		}
		infos = append(infos, SnapshotInfo{
			Index:     0,
			ID:        activeDir,
			CreatedAt: m.CreatedAt,
			Status:    "interrupted_restore",
			Paths:     m.Paths,
			Entries:   len(m.Entries),
		})
		interrupted = "interrupted restore; preview the original restore again or inspect 'chezmoi-sync restore active' to rewind"
	} else if !os.IsNotExist(err) {
		return infos, "", err
	}
	return infos, interrupted, nil
}

type snapshotWrite struct {
	path, sourcePath, action, digest string
}

func (c Client) beginSnapshot(cfg config, writes []snapshotWrite) (*snapshotHandle, error) {
	if err := cfg.checkRoots(); err != nil {
		return nil, err
	}
	stateRoot := filepath.Join(cfg.DestDir, stateDir)
	if err := cfg.journal.dir.Mkdir(snapshotsDir, 0o700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	sRoot := filepath.Join(stateRoot, snapshotsDir)
	existing, err := loadSnapshots(stateRoot)
	if err != nil {
		return nil, err
	}
	seq := uint64(1)
	if len(existing) > 0 {
		seq = existing[0].manifest.Seq + 1
		if seq == 0 {
			return nil, errors.New("snapshot sequence exhausted")
		}
	}
	tok, err := shortToken()
	if err != nil {
		return nil, err
	}
	id := fmt.Sprintf("snap-%06d-%s", seq, tok)
	catalog, err := cfg.journal.dir.OpenRoot(snapshotsDir)
	if err != nil {
		return nil, err
	}
	defer catalog.Close()
	if err := cleanSnapshotStaging(catalog); err != nil {
		return nil, err
	}
	tmpName := "tmp-" + tok
	if err := catalog.Mkdir(tmpName, 0o700); err != nil {
		return nil, err
	}
	defer catalog.RemoveAll(tmpName)
	tmpDir := filepath.Join(sRoot, tmpName)

	tmpBlobs := filepath.Join(tmpDir, blobsDir)
	if err := os.Mkdir(tmpBlobs, 0o700); err != nil {
		return nil, err
	}
	entries, dirs, err := c.captureEnvironment(cfg, tmpBlobs)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(writes))
	for i, write := range writes {
		paths[i] = write.path
		e, ok := entries[write.path]
		if !ok {
			return nil, fmt.Errorf("%q: planned path missing from local snapshot inventory", write.path)
		}
		if filepath.Join(cfg.WorkingTree, filepath.FromSlash(e.Source.RelPath)) != filepath.Clean(write.sourcePath) {
			return nil, fmt.Errorf("%q: source mapping changed: %w", write.path, errChanged)
		}
		e.PlannedAction = write.action
		e.PlannedSHA256 = write.digest
		entries[write.path] = e
	}
	m := snapshotManifest{
		Version:   snapshotVersion,
		ID:        id,
		Seq:       seq,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    snapStatusInProgress,
		HomeRoot:  cfg.DestDir,
		Checkout:  cfg.WorkingTree,
		Paths:     paths,
		Entries:   entries,
		Dirs:      dirs,
	}
	if err := verifyManifestBlobs(tmpDir, m); err != nil {
		return nil, err
	}
	if err := writeManifestAtomic(tmpDir, m); err != nil {
		return nil, err
	}
	if err := cfg.checkRoots(); err != nil {
		return nil, err
	}
	finalDir := filepath.Join(sRoot, id)
	if err := catalog.Rename(tmpName, id); err != nil {
		return nil, err
	}
	_ = cfg.journal.dir.Remove(previewFile)
	if err := syncDir(catalog); err != nil {
		return nil, err
	}
	return &snapshotHandle{stateRoot: stateRoot, dir: finalDir, manifest: m}, nil
}

// Record only directories this sync actually created. An absent parent in
// the pre-sync inventory alone does not authorize removing a later directory.
func (h *snapshotHandle) recordCreated(cfg config) error {
	changed := false
	for parent, info := range cfg.created {
		rel, err := filepath.Rel(cfg.DestDir, parent)
		if err != nil {
			return err
		}
		path := filepath.ToSlash(rel)
		d, ok := h.manifest.Dirs[path]
		if !ok || d.Present {
			return fmt.Errorf("unexpected created directory %q", path)
		}
		if !d.Created {
			d.Created = true
			d.CreatedID = restoreParentID(info)
			h.manifest.Dirs[path] = d
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	return writeManifestAtomic(h.dir, h.manifest)
}

// Capture both post-sync digests at the final verification boundary, including
// unselected paths. No new paths enter a previously committed inventory.
func (h *snapshotHandle) complete(cfg config) error {
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	if err := h.recordCreated(cfg); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(h.manifest.Entries)) {
		e := h.manifest.Entries[path]
		src := filepath.FromSlash(e.Source.RelPath)
		if _, err := missingParents(cfg.DestDir, filepath.FromSlash(path)); err != nil {
			return fmt.Errorf("%q: %w", path, err)
		}
		if _, err := missingParents(cfg.WorkingTree, src); err != nil {
			return fmt.Errorf("%q: %w", path, err)
		}
		home, err := captureHomeEntry(cfg.home, path, "")
		if err != nil {
			return err
		}
		source, err := inspectLiveSource(cfg.checkout, path, src, "")
		if err != nil {
			return err
		}
		e.PostHome, e.PostSource = home, source
		h.manifest.Entries[path] = e
	}
	if err := verifyManifestBlobs(h.dir, h.manifest); err != nil {
		return err
	}
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	h.manifest.Status = snapStatusComplete
	if err := writeManifestAtomic(h.dir, h.manifest); err != nil {
		return err
	}
	return pruneSnapshots(h.stateRoot, cfg.journal.snapshotLimit)
}

// Only a writer holding the sync lock cleans abandoned staging and retired
// directories. A committed in-progress snapshot is never a staging directory.
func cleanSnapshotStaging(catalog *os.Root) error {
	entries, err := fs.ReadDir(catalog.FS(), ".")
	if err != nil {
		return err
	}
	for _, d := range entries {
		token, ok := strings.CutPrefix(d.Name(), "tmp-")
		if !ok || !d.IsDir() || len(token) != 24 {
			continue
		}
		if _, err := hex.DecodeString(token); err != nil {
			continue
		}
		if err := catalog.RemoveAll(d.Name()); err != nil {
			return err
		}
	}
	return nil
}

// Unpublish in one rename. A partial deletion must not break inspection of
// all the other retained snapshots if the process stops during pruning.
func (h *snapshotHandle) discard() error {
	dir := filepath.Join(h.stateRoot, snapshotsDir)
	if err := checkPrivate(dir, true); err != nil {
		return err
	}
	catalog, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer catalog.Close()
	token, err := shortToken()
	if err != nil {
		return err
	}
	tmp := "tmp-" + token
	if err := catalog.Rename(h.manifest.ID, tmp); err != nil {
		return err
	}
	return catalog.RemoveAll(tmp)
}

func pruneSnapshots(stateRoot string, limit int) error {
	if limit < 1 {
		return errors.New("invalid snapshot retention limit")
	}
	snaps, err := loadSnapshots(stateRoot)
	if err != nil {
		return err
	}
	for _, s := range snaps {
		if s.index > limit {
			if err := s.handle().discard(); err != nil {
				return err
			}
		}
	}
	return nil
}
