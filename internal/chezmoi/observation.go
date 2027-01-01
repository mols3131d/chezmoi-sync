package chezmoi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type ManagedFile struct {
	Absolute, SourceAbsolute string
}

type Entry struct {
	Type           string      `json:"type"`
	ContentsSHA256 string      `json:"contentsSHA256,omitempty"`
	Mode           os.FileMode `json:"mode"`
}

type targetEntry struct {
	Type, Contents string
	Perm           os.FileMode
}

type Observation struct {
	File                                   ManagedFile
	HomeDigest, TargetDigest, SourceDigest string
	Mode, HomeMode, SourceMode             os.FileMode
}

type FileInspection struct {
	Observation
	HomeContents      []byte
	RenderMatchesDump bool
}

func (c Client) Baselines() (map[string]Entry, error) {
	var state map[string]Entry
	err := c.decode(&state, "state", "get-bucket", "--bucket=entryState", "--format=json")
	return state, err
}

func (c Client) Observe(cfg Config, path string, f ManagedFile) (FileInspection, string, error) {
	observed := FileInspection{Observation: Observation{File: f}}
	if filepath.Clean(f.Absolute) != filepath.Join(cfg.DestDir, path) {
		return observed, "", errors.New("inconsistent chezmoi destination")
	}
	name := filepath.Base(f.SourceAbsolute)
	if isSpecialSource(f.SourceAbsolute) {
		return observed, "special source", nil
	}
	if _, err := missingParents(cfg.DestDir, path); err != nil {
		return observed, "unsafe or inaccessible parent directory", nil
	}
	home, err := ReadFile(f.Absolute)
	if errors.Is(err, errNotRegular) {
		return observed, "destination is not a regular file", nil
	}
	if err != nil {
		return observed, "", err
	}
	srcRel, err := filepath.Rel(cfg.WorkingTree, f.SourceAbsolute)
	if err != nil || !filepath.IsLocal(srcRel) {
		return observed, "source outside working tree", nil
	}
	if _, err := missingParents(cfg.WorkingTree, srcRel); err != nil {
		return observed, "unsafe or inaccessible source parent", nil
	}
	source, err := ReadFile(f.SourceAbsolute)
	if errors.Is(err, errNotRegular) {
		return observed, "source is not a regular file", nil
	}
	if err != nil {
		return observed, "", err
	}
	if source.Digest == "" {
		return observed, "", os.ErrNotExist
	}
	var dump map[string]targetEntry
	if err := c.decode(&dump, "dump", "--format=json", "--recursive=false", "--parent-dirs", "--", f.Absolute); err != nil {
		return observed, "", err
	}
	entry := dump[path]
	if entry.Type != "file" {
		return observed, "expected an ordinary file target", nil
	}
	target := []byte(entry.Contents)
	// JSON replaces invalid UTF-8. Templates also need an independent
	// render before we offer manual edit guidance.
	template := strings.HasSuffix(name, ".tmpl")
	if template || strings.ContainsRune(entry.Contents, utf8.RuneError) {
		target, err = c.output("cat", "--", f.Absolute)
		if err != nil {
			return observed, "", err
		}
	}
	observed.Mode, observed.HomeMode, observed.SourceMode = entry.Perm, home.Mode, source.Mode
	observed.HomeDigest, observed.TargetDigest, observed.SourceDigest = home.Digest, Digest(target), source.Digest
	observed.HomeContents = home.Contents
	observed.RenderMatchesDump = template && entry.Contents == string(target)
	return observed, "", nil
}
