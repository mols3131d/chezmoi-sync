package syncer

import (
	"errors"
	"fmt"

	"github.com/mols3131d/chezmoi-sync/internal/chezmoi"
)

func (c Client) apply(cfg chezmoi.Config, result *Report) error {
	var completed []*Change
	var notAttempted []string
	var writeErr error
	for i := range result.Changes {
		item := &result.Changes[i]
		if item.Action == review {
			result.Skipped = append(result.Skipped, item.Path)
			continue
		}
		if writeErr != nil {
			notAttempted = append(notAttempted, item.Path)
			continue
		}
		if err := c.recheck(cfg, *item); err != nil {
			result.Failed = append(result.Failed, item.Path)
			writeErr = fmt.Errorf("%q: %w", item.Path, err)
		} else if err := c.write(cfg, *item); err != nil {
			result.Failed = append(result.Failed, item.Path)
			writeErr = fmt.Errorf("%q: %w; inspect before retrying", item.Path, err)
		} else if err := verifyWrite(cfg, *item); err != nil {
			result.Unverified = append(result.Unverified, item.Path)
			writeErr = err
		} else {
			completed = append(completed, item)
		}
	}
	result.Skipped = append(result.Skipped, notAttempted...)
	// A later native command or hook may change an earlier result.
	for _, item := range completed {
		if err := verifyWrite(cfg, *item); err != nil {
			result.Unverified = append(result.Unverified, item.Path)
			writeErr = errors.Join(writeErr, err)
		} else {
			result.Applied = append(result.Applied, item.Path)
		}
	}
	return writeErr
}

func (c Client) recheck(cfg chezmoi.Config, item Change) error {
	if err := cfg.CheckRoots(); err != nil {
		return err
	}
	current, err := c.ReadConfig()
	if err != nil {
		return err
	}
	if current.DestDir != cfg.DestDir || current.SourceDir != cfg.SourceDir || current.WorkingTree != cfg.WorkingTree {
		return fmt.Errorf("configuration: %w", chezmoi.ErrChanged)
	}
	plan, err := c.plan(cfg, map[string]bool{item.Path: true}, false)
	if err != nil {
		return err
	}
	if len(plan) != 1 || plan[0].Action != item.Action || plan[0].Observation != item.Observation || plan[0].base != item.base {
		return chezmoi.ErrChanged
	}
	if err := c.CheckMapping(item.File); err != nil {
		return err
	}
	return cfg.CheckRoots()
}

func (c Client) write(cfg chezmoi.Config, item Change) error {
	switch item.Action {
	case deploy:
		return c.Apply(cfg.DestDir, item.Path)
	case capture:
		return c.ReAdd(item.File.Absolute)
	default:
		return fmt.Errorf("cannot execute action %q", item.Action)
	}
}
