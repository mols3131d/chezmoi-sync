package syncer

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Store recovery data outside the source checkout.
const stateDir = ".chezmoi-sync"

// A custom source or checkout can be the destination root itself. Never
// introduce a lock or a recovery record into the set of managed files.
func (c Client) checkJournalLocation(cfg config) error {
	home, err := filepath.EvalSymlinks(cfg.DestDir)
	if err != nil {
		return err
	}
	state := filepath.Join(home, stateDir)
	within := func(base, path string) bool {
		rel, err := filepath.Rel(base, path)
		return err == nil && filepath.IsLocal(rel)
	}
	source, err := c.sourcePath()
	if err != nil {
		return err
	}
	for _, path := range []string{cfg.WorkingTree, cfg.SourceDir, source} {
		resolved, err := resolveSourceRoot(path)
		if err != nil {
			return err
		}
		if within(resolved, state) || within(state, resolved) {
			return errors.New("sync state directory overlaps the chezmoi source or checkout")
		}
	}
	return nil
}

// Git does not track empty directories. A .chezmoiroot subdirectory can
// disappear after a deletion or be introduced by the next update. Resolve
// the existing prefix for overlap checks, but never accept a dangling link.
func resolveSourceRoot(path string) (string, error) {
	var suffix string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(resolved, suffix), nil
		}
		if !os.IsNotExist(err) || filepath.Dir(path) == path {
			return "", err
		}
		if _, linkErr := os.Lstat(path); !os.IsNotExist(linkErr) {
			return "", err
		}
		suffix = filepath.Join(filepath.Base(path), suffix)
		path = filepath.Dir(path)
	}
}

// Recovery identifies the uncertain step and its position in the original plan.
type Recovery struct {
	Path    string   `json:"path"`
	Action  string   `json:"action"`
	Stage   string   `json:"stage"`
	Parents []string `json:"parents,omitempty"`
	Earlier []string `json:"earlier,omitempty"`
	Later   []string `json:"later,omitempty"`
}

type intent struct {
	Recovery
	name                   string // assigned locally, never read from JSON
	SnapshotID             string `json:",omitempty"`
	Version                int
	Home, Checkout, Source string
	Previous               *entry
	Expected               entry
	SourceMode             os.FileMode
}

type journal struct {
	dir           *os.Root
	snapshotLimit int
	lock          *os.File
	current       *intent
	snapshot      *snapshotHandle
	pending       []*intent
}

func (j *journal) close() {
	if j.lock != nil {
		j.lock.Close()
	}
	if j.dir != nil {
		j.dir.Close()
	}
}

func (j *journal) check(home *os.Root) error {
	info, err := home.Lstat(stateDir)
	if err != nil {
		return err
	}
	held, err := j.dir.Stat(".")
	if err != nil || !info.IsDir() || !os.SameFile(held, info) {
		return errors.New("sync state directory changed")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return errors.New("sync state directory must be private (0700)")
	}
	// The Windows handle denies deletion and even Lstat while held.
	if j.lock != nil && runtime.GOOS != "windows" {
		info, err := j.dir.Lstat("lock")
		if err != nil {
			return err
		}
		held, err := j.lock.Stat()
		if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, held) {
			return errors.New("sync lock changed")
		}
	}
	return nil
}

func openJournal(home *os.Root, write bool) (*journal, error) {
	j := &journal{}
	if write {
		if err := home.Mkdir(stateDir, 0o700); err != nil && !os.IsExist(err) {
			return nil, err
		}
	}
	info, err := home.Lstat(stateDir)
	if !write && os.IsNotExist(err) {
		return j, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("expected a dedicated .chezmoi-sync directory")
	}
	j.dir, err = home.OpenRoot(stateDir)
	if err != nil {
		return nil, err
	}
	if err = j.check(home); err == nil && write {
		if j.lock, err = lockJournal(j.dir); err != nil {
			err = fmt.Errorf("cannot lock sync state (another writer may still be running): %w", err)
		} else {
			err = j.check(home)
		}
	}
	// Pin one policy for listing, restore selection and rotation throughout the command.
	if err == nil {
		j.snapshotLimit, err = readSnapshotLimit(j.dir)
	}
	if err != nil {
		j.close()
		return nil, err
	}
	return j, nil
}

func reserved(path string) bool {
	top, _, _ := strings.Cut(filepath.ToSlash(path), "/")
	return strings.EqualFold(top, stateDir)
}

func (r intent) valid() bool {
	stage := filepath.Base(r.Stage)
	for _, parent := range r.Parents {
		if r.Action != deploy || parent == "" || !strings.HasPrefix(r.Path, parent+"/") {
			return false
		}
	}
	return r.Version == 1 && (r.Action == capture || r.Action == deploy) &&
		filepath.IsLocal(r.Path) && filepath.ToSlash(filepath.Clean(r.Path)) == r.Path &&
		!reserved(r.Path) && !strings.ContainsAny(r.Path, "\r\n") &&
		filepath.IsLocal(r.Stage) && strings.HasPrefix(stage, ".chezmoi-sync-") &&
		filepath.IsAbs(r.Source) && filepath.IsAbs(r.Home) && filepath.IsAbs(r.Checkout) &&
		r.Expected.Type == "file" && len(r.Expected.ContentsSHA256) == 64
}

// Keep the records discoverable even if a displaced source no longer appears
// in chezmoi managed. Never use a stored filename as a target for file writes.
func (j *journal) load(selected map[string]bool, report *Report) error {
	if j.dir == nil {
		return nil
	}
	files, err := fs.ReadDir(j.dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, file := range files {
		name := file.Name()
		if !strings.HasPrefix(name, "run-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		if !file.Type().IsRegular() {
			return fmt.Errorf("invalid recovery record %q", name)
		}
		data, err := j.dir.ReadFile(name)
		if err != nil {
			return err
		}
		var r intent
		if json.Unmarshal(data, &r) != nil || !r.valid() {
			return fmt.Errorf("invalid recovery record %q; inspect before syncing", name)
		}
		r.name = name
		j.pending = append(j.pending, &r)
		if len(selected) > 0 && !selected[r.Path] {
			continue
		}
		j.current = &r
		report.Recovery = append(report.Recovery, r.Recovery)
	}
	return nil
}

type journalWrite struct {
	path, sourcePath, action string
	previous                 *entry
	expected                 entry
	sourceMode               os.FileMode
	missingParents           map[string]os.FileMode
}

// Keep an independent record for each write through final verification.
// A later failure can make it impossible to save another record.
func (j *journal) begin(cfg config, write journalWrite, earlier, later []string) error {
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	target := write.path
	if write.action == capture {
		rel, err := filepath.Rel(cfg.WorkingTree, write.sourcePath)
		if err != nil || !filepath.IsLocal(rel) {
			return errors.New("source outside working tree")
		}
		target = rel
	}
	stage := filepath.Join(filepath.Dir(target), ".chezmoi-sync-"+rand.Text())
	r := &intent{
		Version: 1, Home: cfg.DestDir, Checkout: cfg.WorkingTree, Source: write.sourcePath,
		Recovery: Recovery{Path: write.path, Action: write.action, Stage: filepath.ToSlash(stage), Earlier: earlier, Later: later},
		Previous: write.previous, Expected: write.expected, SourceMode: write.sourceMode,
	}
	if write.action == capture {
		// Keep stricter source permissions and apply chezmoi's effective
		// umask to the replacement. Recovery needs the installed mode.
		r.SourceMode &^= cfg.Umask.Perm()
	} else {
		for p := filepath.Dir(write.path); p != "."; p = filepath.Dir(p) {
			path := filepath.Join(cfg.DestDir, p)
			if _, needed := write.missingParents[path]; needed && cfg.created[path] == nil {
				r.Parents = append(r.Parents, filepath.ToSlash(p))
			}
		}
	}
	if j.snapshot != nil {
		r.SnapshotID = j.snapshot.manifest.ID
	}
	if !r.valid() {
		return errors.New("invalid sync intent")
	}
	return j.save(r)
}

func (j *journal) save(r *intent) error {
	r.name = "run-" + rand.Text() + ".json"
	tmp := "tmp-" + rand.Text()
	f, err := j.dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer j.dir.Remove(tmp)
	if err = json.NewEncoder(f).Encode(r); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err = j.dir.Rename(tmp, r.name); err != nil {
		return err
	}
	j.current = r
	return syncDir(j.dir)
}

func (j *journal) clear(r *intent) error {
	if err := j.dir.Remove(r.name); err != nil {
		return err
	}
	r.name = ""
	if j.current == r {
		j.current = nil
	}
	return syncDir(j.dir)
}

// Report records that are still on disk, including failed removals.
func (j *journal) finish(r *intent, keep bool, result *Report) error {
	if r == nil {
		return nil
	}
	var err error
	if !keep {
		err = j.clear(r)
	}
	if r.name != "" {
		result.Recovery = append(result.Recovery, r.Recovery)
	}
	return err
}

func (r intent) checkStage(cfg config) error {
	root := cfg.home
	if r.Action == capture {
		root = cfg.checkout
	}
	if _, err := root.Lstat(filepath.FromSlash(r.Stage)); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("review retained files at %q before recovery", r.Stage)
}

// Legacy records have no snapshot. They must still be reconciled with
// recover. A modern interrupted batch can instead rewind its own snapshot.
func (j *journal) checkRewind(cfg config, selector string, snapshots []SnapshotInfo) error {
	for _, r := range j.pending {
		if r.SnapshotID == "" || r.Home != cfg.DestDir || r.Checkout != cfg.WorkingTree ||
			(selector != r.SnapshotID && selector != activeDir) {
			return errors.New("unfinished write; inspect with recover before restoring")
		}
		if err := r.checkStage(cfg); err != nil {
			return err
		}
		if !slices.ContainsFunc(snapshots, func(s SnapshotInfo) bool {
			return s.Status == snapStatusInProgress && s.ID == r.SnapshotID && slices.Contains(s.Paths, r.Path)
		}) {
			return errors.New("no matching interrupted snapshot; inspect with recover")
		}
	}
	return nil
}

// Called after verifying the complete rewind. A crash while removing records
// leaves the active bundle and the interrupted snapshot for another attempt.
func (j *journal) clearRestored(id string) error {
	for _, r := range j.pending {
		if r.SnapshotID != id {
			return errors.New("unexpected recovery record during restore")
		}
		if err := j.clear(r); err != nil {
			return err
		}
	}
	return nil
}
