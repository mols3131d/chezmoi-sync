package syncer

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf8"
)

func (c Client) sync(cfg config, write bool, result *Report) error {
	for _, item := range result.Changes {
		if item.Action == review {
			return errors.New("review required; resolve or select individual safe paths")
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
			if _, err := c.output("apply", "--dry-run", "--error-on-conflict", "--recursive=false", "--include=files", "--", item.file.Absolute); err != nil {
				return fmt.Errorf("%q: %w", item.Path, err)
			}
		}
	}
	result.Checked = true
	if !write {
		return nil
	}
	for _, item := range result.Changes {
		if err := c.writeFile(cfg, item); err != nil {
			return fmt.Errorf("%q: %w; recheck status before retrying", item.Path, err)
		}
		result.Applied = append(result.Applied, item.Path)
	}
	return nil
}

// Recheck the bytes on both sides before each write. Earlier changes can
// affect later templates, even when no other process is editing the files.
func (c Client) candidate(cfg config, item Change) ([]byte, error) {
	if _, err := missingParents(cfg.DestDir, item.Path); err != nil {
		return nil, err
	}
	f := item.file
	local, hash, err := readFile(f.Absolute)
	if err != nil {
		return nil, err
	}
	target, err := c.output("cat", "--", f.Absolute)
	if err != nil {
		return nil, err
	}
	if hash != item.home || digest(target) != item.target {
		return nil, errors.New("file changed since planning")
	}
	if item.Action == capture {
		// Re-add is only safe when the source is the untransformed baseline.
		rel, err := filepath.Rel(cfg.WorkingTree, f.SourceAbsolute)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, errors.New("source outside working tree")
		}
		if _, err := missingParents(cfg.WorkingTree, rel); err != nil {
			return nil, err
		}
		_, sourceHash, err := readFile(f.SourceAbsolute)
		if err != nil || sourceHash != item.target {
			return nil, errors.New("source changed or needs manual editing")
		}
		target = local
	}
	if !utf8.Valid(target) || bytes.IndexByte(target, 0) >= 0 {
		return nil, errors.New("automatic sync requires a text file")
	}
	return target, nil
}

func (c Client) writeFile(cfg config, item Change) error {
	if _, err := c.candidate(cfg, item); err != nil {
		return err
	}
	path := item.file.Absolute
	if item.Action == capture {
		if _, err := c.output("re-add", "--recursive=false", "--", path); err != nil {
			return err
		}
	} else {
		parents, err := missingParents(cfg.DestDir, item.Path)
		if err != nil {
			return err
		}
		for _, parent := range parents {
			if _, err := c.output("apply", "--include=dirs", "--recursive=false", "--error-on-conflict", "--", parent); err != nil {
				return err
			}
		}
		if _, err := c.output("apply", "--include=files", "--recursive=false", "--error-on-conflict", "--", path); err != nil {
			return err
		}
	}
	_, err := c.output("verify", "--recursive=false", "--", path)
	return err
}
