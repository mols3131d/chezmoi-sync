// Package syncer plans and checks changes before applying them through chezmoi.
package syncer

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Request selects a command and optional destination paths.
type Request struct {
	Command              string
	Paths                []string
	Apply, DryRun, Force bool
}

func (r Request) valid() bool {
	if r.Force && (r.Command != "restore" || !r.Apply) {
		return false
	}
	switch r.Command {
	case "status":
		return !r.Apply && !r.DryRun
	case "update", "snapshot list":
		return !r.Apply && !r.DryRun && len(r.Paths) == 0
	case "sync":
		return !(r.Apply && r.DryRun)
	case "restore":
		return len(r.Paths) == 1 && r.Paths[0] != "" && !(r.Apply && r.DryRun)
	case "recover":
		return len(r.Paths) == 1 && !r.DryRun
	default:
		return false
	}
}

// Report contains file decisions and verified writes, without file contents.
type Report struct {
	// Destination root for the human-readable report only.
	DestDir        string          `json:"-"`
	Git            *Repository     `json:"git"`
	Changes        []Change        `json:"changes"`
	Checked        bool            `json:"checked"`
	Applied        []string        `json:"applied,omitempty"`
	Unverified     []string        `json:"unverified,omitempty"`
	Failed         []string        `json:"failed,omitempty"`
	Skipped        []string        `json:"skipped,omitempty"`
	Remaining      []string        `json:"remaining,omitempty"`
	Recovery       []Recovery      `json:"recovery,omitempty"`
	Recovered      []string        `json:"recovered,omitempty"`
	Snapshots      []SnapshotInfo  `json:"snapshots,omitempty"`
	RestoreApplied bool            `json:"restore_applied,omitempty"`
	RestoreID      string          `json:"restore_id,omitempty"`
	Restore        []RestoreAction `json:"restore,omitempty"`
	Restored       []string        `json:"restored,omitempty"`
	LaterEdits     []string        `json:"later_edits,omitempty"`
	Interrupted    string          `json:"interrupted,omitempty"`
	Error          string          `json:"error,omitempty"`
}

// Run defaults to a preview for sync requests. A failed write may leave
// previously verified paths in the returned report.
func (c Client) Run(req Request) (Report, error) {
	var result Report
	if !req.valid() {
		return result, errors.New("invalid command or flags, see chezmoi-sync --help")
	}
	cfg, err := c.config()
	if err != nil {
		return result, err
	}
	result.DestDir = cfg.DestDir
	if err := cfg.openRoots(); err != nil {
		return result, err
	}
	defer cfg.closeRoots()
	var selected map[string]bool
	if req.Command != "restore" {
		selected, err = selection(cfg.DestDir, req.Paths)
		if err != nil {
			return result, err
		}
	}
	if err := c.checkJournalLocation(cfg); err != nil {
		return result, err
	}
	// A restore preview also saves its confirmation under the lock.
	if req.Command == "restore" {
		if _, err := cfg.home.Lstat(stateDir); errors.Is(err, os.ErrNotExist) {
			return result, errors.New("no pre-sync snapshots available")
		} else if err != nil {
			return result, err
		}
	}
	j, err := openJournal(cfg.home, req.Apply || req.Command == "update" || req.Command == "restore")
	if err != nil {
		return result, err
	}
	defer j.close()
	if j.dir != nil {
		cfg.journal = j
	}
	if req.Command == "snapshot list" {
		err = result.readSnapshots(cfg)
		return result, err
	}
	// Every write snapshots the full inventory, including unselected files.
	recordsFor := selected
	if req.Command == "sync" {
		recordsFor = nil
	}
	if err := j.load(recordsFor, &result); err != nil {
		return result, err
	}
	if err := result.readSnapshots(cfg); err != nil {
		return result, err
	}
	if len(result.Recovery) > 0 && req.Command == "restore" {
		if err := j.checkRewind(cfg, req.Paths[0], result.Snapshots); err != nil {
			return result, err
		}
	} else if len(result.Recovery) > 0 && req.Command != "recover" {
		if req.Command != "status" {
			return result, errors.New("unfinished sync; review with chezmoi-sync recover before retrying")
		}
		cfg.pending = make(map[string]bool)
		for _, r := range result.Recovery {
			cfg.pending[r.Path] = true
		}
	}
	if result.Interrupted != "" && (req.Command == "sync" || req.Command == "update") {
		return result, errors.New(result.Interrupted)
	}
	result.Git, err = gitStatus(cfg.WorkingTree)
	if err != nil {
		return result, err
	}
	if result.Git != nil && result.Git.Conflicted {
		return result, errors.New("resolve Git conflicts before evaluating the source")
	}
	if req.Command == "restore" {
		err = c.restore(cfg, req.Paths[0], req.Apply, req.Force, &result)
		result.RestoreApplied = req.Apply && err == nil
		if result.RestoreApplied && result.RestoreID != activeDir {
			result.Recovery = nil
		}
		if req.Apply {
			err = errors.Join(err, result.readSnapshots(cfg))
			if result.Git != nil {
				var gitErr error
				result.Git, gitErr = gitStatus(cfg.WorkingTree)
				err = errors.Join(err, gitErr)
			}
		}
		return result, err
	}
	if req.Command == "recover" {
		if len(result.Recovery) != 1 {
			return result, errors.New("expected exactly one unfinished sync for this path")
		}
		if slices.ContainsFunc(result.Snapshots, func(s SnapshotInfo) bool { return s.ID == activeDir }) {
			return result, errors.New("finish or undo the interrupted restore before recovery")
		}
		err = c.recover(cfg, req.Apply, &result)
		if req.Apply {
			err = errors.Join(err, result.readSnapshots(cfg))
		}
		return result, err
	}
	if req.Command == "update" {
		if cfg.Update.Command != "" {
			return result, errors.New("update requires the default chezmoi update command")
		}
		g := result.Git
		if g == nil || !g.Upstream || g.Dirty || g.Ahead > 0 {
			return result, errors.New("update needs a clean checkout with an upstream and no unpushed commits")
		}
		if _, err := c.run(j.lock, "update", "--apply=false"); err != nil {
			return result, err
		}
		return c.Run(Request{Command: "status"})
	}
	result.Changes, err = c.plan(cfg, selected, req.Command == "sync")
	if err != nil || req.Command != "sync" || len(result.Changes) == 0 {
		return result, err
	}
	if g := result.Git; g != nil && g.Behind > 0 {
		return result, errors.New("checkout is behind its cached upstream; update and review first")
	}
	cfg.created = make(map[string]os.FileInfo)
	err = c.sync(cfg, req.Apply, &result)
	// An attempted write can create parents and change template output
	// even if no file was installed.
	if j.snapshot != nil {
		refreshErr := c.refresh(cfg, selected, &result)
		// Follow-up changes outside the original plan do not invalidate
		// a fully verified batch. Keep partial or uncertain work in progress.
		if len(result.Recovery) == 0 && len(result.Unverified) == 0 {
			if len(result.Applied) == 0 && len(cfg.created) == 0 {
				err = errors.Join(err, j.snapshot.discard())
			} else if err == nil && len(result.Applied) == len(result.Changes) {
				err = j.snapshot.complete(cfg)
			}
		}
		err = errors.Join(err, refreshErr, result.readSnapshots(cfg))
	}
	return result, err
}

// Even a partial batch can invalidate a template outside the initial plan.
// Never expand an explicit selection or write a second plan.
func (c Client) refresh(cfg config, selected map[string]bool, result *Report) error {
	if err := cfg.checkRoots(); err != nil {
		result.Unverified = append(result.Unverified, result.Applied...)
		result.Applied = nil
		return err
	}
	var gitErr error
	if result.Git != nil {
		result.Git, gitErr = gitStatus(cfg.WorkingTree)
	}
	if len(selected) > 0 && len(result.Applied) == 0 {
		return gitErr
	}
	// Reuse the same path groups as the plan. A template can depend on
	// other arguments even when each path verifies by itself.
	_, pending, err := c.selectedStatus(cfg, selected)
	var verifyErr error
	if err != nil {
		// A partial status cannot confirm a clean result. Keep any known
		// pending paths without claiming that other writes are verified.
		verifyErr = fmt.Errorf("refresh after sync: %w", err)
		result.Unverified = append(result.Unverified, result.Applied...)
		result.Applied = nil
	}
	// A written path still pending under the original request belongs in unverified.
	verified := result.Applied[:0]
	for _, path := range result.Applied {
		if _, changed := pending[path]; changed {
			result.Unverified = append(result.Unverified, path)
			verifyErr = errors.New("final verification failed: written paths still have pending changes")
			continue
		}
		verified = append(verified, path)
	}
	result.Applied = verified
	for _, group := range [][]string{result.Failed, result.Skipped, result.Unverified} {
		for _, path := range group {
			delete(pending, path)
		}
	}
	result.Remaining = slices.Sorted(maps.Keys(pending))
	if len(result.Remaining) > 0 {
		return errors.Join(gitErr, verifyErr, errors.New("remaining changes after sync; review the new plan"))
	}
	return errors.Join(gitErr, verifyErr)
}

func selection(home string, paths []string) (map[string]bool, error) {
	selected := make(map[string]bool)
	for _, path := range paths {
		path = strings.TrimPrefix(filepath.ToSlash(path), "~/")
		if filepath.IsAbs(path) {
			var err error
			path, err = filepath.Rel(home, path)
			if err != nil {
				return nil, err
			}
		}
		if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
			return nil, fmt.Errorf("expected a home file: %q", path)
		}
		selected[filepath.ToSlash(filepath.Clean(path))] = true
	}
	return selected, nil
}

func (r *Report) readSnapshots(cfg config) error {
	snapshots, interrupted, err := inspectSnapshots(cfg)
	if err != nil {
		return err
	}
	r.Snapshots, r.Interrupted = snapshots, interrupted
	return nil
}
