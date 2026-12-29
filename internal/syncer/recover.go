package syncer

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Recovery never installs file contents, removes staged files, or infers a
// deletion. Only repair a missing baseline for the exact checked result. A
// manual reconciliation is also complete if chezmoi already recorded it.
func (c Client) recover(cfg config, apply bool, result *Report) error {
	j := cfg.journal
	r := j.current
	item, record, err := c.reconcile(cfg, *r)
	if err != nil {
		return fmt.Errorf("%q: review required: %w", r.Path, err)
	}
	result.Checked = true
	if !apply {
		return nil
	}
	if record {
		if err := c.recordWrite(cfg, item.file.Absolute, r.Expected); err != nil {
			return err
		}
	}
	// Recheck after the child exits. A lost response or a concurrent edit
	// must leave the same operation available to inspect on the next run.
	confirmed, missing, err := c.reconcile(cfg, *r)
	if err != nil {
		return err
	}
	if missing {
		return errors.New("recovery could not confirm the recorded baseline")
	}
	// A user may have reconciled a different result before recovery. The
	// second check must confirm that same result, including source mode,
	// which is not part of chezmoi's destination baseline.
	if confirmed.file != item.file || confirmed.expected() != item.expected() ||
		!sameFileMode(confirmed.sourceMode, item.sourceMode) {
		return errors.New("files or permissions changed during recovery; review again")
	}
	// Keep the final per-file record until the full snapshot is durable.
	// A retry after an interrupted cleanup can encounter an already
	// completed snapshot. Legacy records have no snapshot ID.
	if r.SnapshotID != "" && len(j.pending) == 1 {
		if err := finishRecoveredSnapshot(cfg, r); err != nil {
			return err
		}
	}
	if err := j.clear(r); err != nil {
		return err
	}
	result.Recovered = []string{r.Path}
	result.Recovery = nil
	return nil
}

func (c Client) reconcile(cfg config, r intent) (Change, bool, error) {
	var item Change
	if cfg.DestDir != r.Home || cfg.WorkingTree != r.Checkout {
		return item, false, errors.New("sync roots differ from the interrupted operation")
	}
	if err := cfg.checkRoots(); err != nil {
		return item, false, err
	}
	if err := r.checkStage(cfg); err != nil {
		return item, false, err
	}
	files, statuses, err := c.selectedStatus(cfg, map[string]bool{r.Path: true})
	if errors.Is(err, errUnmanaged) {
		return item, false, c.confirmRemoval(cfg, r)
	}
	if err != nil {
		return item, false, err
	}
	f := files[r.Path]
	if f.SourceAbsolute != r.Source || statuses[r.Path] != "" {
		return item, false, errors.New("source mapping or file state changed; reconcile both files first")
	}
	item = Change{Path: r.Path, Status: "  ", file: f}
	if err := c.inspect(cfg, &item, entry{}, false); err != nil {
		return item, false, err
	}
	if item.home == "" || item.home != item.target || !sameFileMode(item.mode, item.homeMode) {
		return item, false, errors.New("both files and permissions must agree")
	}
	item.Action = r.Action
	if err := c.checkMapping(item); err != nil {
		return item, false, err
	}
	if _, err := c.checkedBytes(cfg, item); err != nil {
		return item, false, err
	}
	if err := c.verify(item); err != nil {
		return item, false, err
	}
	// Read the baseline last, after other chezmoi commands have completed.
	state, err := c.baselines()
	if err != nil {
		return item, false, err
	}
	if err := r.checkParentState(cfg, state, false); err != nil {
		return item, false, err
	}
	base, known := state[filepath.ToSlash(f.Absolute)]
	current := item.expected()
	record := !known || base != current
	if record {
		if current != r.Expected || !sameFileMode(item.sourceMode, r.SourceMode) ||
			known != (r.Previous != nil) || (known && base != *r.Previous) {
			return item, false, errors.New("files or baseline differ from the interrupted operation")
		}
	}
	return item, record, cfg.checkRoots()
}

// A manually reconciled file alone cannot protect a subsequent deletion
// of its directory. Check any parents that the interrupted step could create.
func (r intent) checkParentState(cfg config, state map[string]entry, removed bool) error {
	for _, parent := range r.Parents {
		info, err := cfg.home.Lstat(filepath.FromSlash(parent))
		if removed && os.IsNotExist(err) {
			continue // Valid only for a completed manual removal.
		}
		if err != nil {
			return err
		}
		base := state[filepath.ToSlash(filepath.Join(cfg.DestDir, parent))]
		if !info.IsDir() || base.Type != "dir" || !sameFileMode(info.Mode(), base.Mode) {
			return fmt.Errorf("confirm parent %q and its directory baseline with chezmoi", parent)
		}
	}
	return nil
}

// A user may have deliberately finished removing the file with chezmoi.
// Only acknowledge a completed removal. Never delete a file or a state key.
func (c Client) confirmRemoval(cfg config, r intent) error {
	// The normal selection omits directories, and a templated ignore
	// rule may hide entries from a subset of commands.
	var managed map[string]managedFile
	if err := c.decode(&managed, "managed", "--path-style=all", "--format=json", "--exclude=none"); err != nil {
		return err
	}
	if _, ok := managed[r.Path]; ok {
		return errors.New("path is still managed")
	}
	target := filepath.Join(cfg.DestDir, r.Path)
	// With no included types, status performs target lookup without
	// evaluating the contents of a replacement entry.
	for _, args := range [][]string{
		{"source-path", "--", target},
		{"status", "--include=none", "--recursive=false", "--", target},
	} {
		_, err := c.output(args...)
		if err == nil {
			return errors.New("source mapping still exists")
		}
		// Only the explicit negative lookup confirms absence. Never
		// treat a command failure or malformed configuration as removal.
		exit, ok := errors.AsType[*exec.ExitError](err)
		if !ok || exit.ExitCode() != 1 ||
			!strings.HasSuffix(filepath.ToSlash(strings.TrimSpace(string(exit.Stderr))), filepath.ToSlash(target)+": not managed") {
			return errors.New("could not confirm absence of the source mapping")
		}
	}
	source, err := filepath.Rel(cfg.WorkingTree, r.Source)
	if err != nil || !filepath.IsLocal(source) {
		return errors.New("unexpected source location")
	}
	for _, side := range []struct {
		root *os.Root
		path string
	}{
		{cfg.home, r.Path}, {cfg.checkout, source},
	} {
		if _, err := missingParents(side.root.Name(), side.path); err != nil {
			return err
		}
		if _, err := side.root.Lstat(filepath.FromSlash(side.path)); !os.IsNotExist(err) {
			if err != nil {
				return err
			}
			return errors.New("unmanaged file still present")
		}
	}
	state, err := c.baselines()
	if err != nil {
		return err
	}
	if _, ok := state[filepath.ToSlash(filepath.Join(cfg.DestDir, r.Path))]; ok {
		return errors.New("unmanaged file still has a recorded baseline")
	}
	if err := r.checkParentState(cfg, state, true); err != nil {
		return err
	}
	return cfg.checkRoots()
}

func finishRecoveredSnapshot(cfg config, r *intent) error {
	snaps, err := loadSnapshots(filepath.Join(cfg.DestDir, stateDir))
	if err != nil {
		return err
	}
	for _, s := range snaps {
		if s.manifest.ID != r.SnapshotID {
			continue
		}
		if s.manifest.HomeRoot != cfg.DestDir || s.manifest.Checkout != cfg.WorkingTree || !slices.Contains(s.manifest.Paths, r.Path) {
			return errors.New("snapshot does not match the interrupted write")
		}
		if s.manifest.Status == snapStatusComplete {
			return verifyManifestBlobs(s.dir, s.manifest)
		}
		return s.handle().complete(cfg)
	}
	return errors.New("missing snapshot for the interrupted write")
}
