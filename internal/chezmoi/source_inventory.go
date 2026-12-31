package chezmoi

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A plain scan is enough to decline source trees that cannot be listed safely.
// Native managed can download archives even when external entries are excluded.
func (c Client) inspectSource(all bool) (map[string]bool, error) {
	raw, err := c.output("source-path")
	if err != nil {
		return nil, err
	}
	root := strings.TrimRight(string(raw), "\r\n")
	if !filepath.IsAbs(root) {
		return nil, errors.New("expected an absolute chezmoi source path")
	}

	creates := make(map[string]bool)
	source := os.DirFS(root)
	err = fs.WalkDir(source, ".", func(path string, entry fs.DirEntry, err error) error {
		if path == "." && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || path == "." {
			return err
		}

		name := entry.Name()
		switch {
		case isExternalManifest(name):
			return fmt.Errorf("external manifest %q is not supported; use chezmoi directly", path)
		case (entry.IsDir() || entry.Type()&fs.ModeSymlink != 0) &&
			strings.HasPrefix(strings.TrimPrefix(name, "remove_"), "external_"):
			return fmt.Errorf("external directory %q is not supported; use chezmoi directly", path)
		case name == ".chezmoiremove" || name == ".chezmoiremove.tmpl":
			if !entry.Type().IsRegular() {
				return fmt.Errorf("non-regular removal rule %q is not supported; use chezmoi directly", path)
			}
			if all {
				return fmt.Errorf("cannot list all managed changes with %q; select paths explicitly", path)
			}
		case name == ".chezmoiignore" || name == ".chezmoiignore.tmpl":
			if !entry.Type().IsRegular() {
				return fmt.Errorf("non-regular ignore rule %q is not supported; use chezmoi directly", path)
			}
			if !all {
				return nil
			}
			data, err := fs.ReadFile(source, path)
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte("{{")) || bytes.Contains(data, []byte("chezmoi:template:")) {
				return fmt.Errorf("cannot list all managed changes with templated ignore %q; select paths explicitly", path)
			}
		case entry.IsDir() && strings.HasPrefix(name, "."):
			return fs.SkipDir
		case all && !entry.IsDir() && strings.HasPrefix(name, "create_"):
			creates[filepath.Join(root, path)] = true
		}
		return nil
	})
	return creates, err
}

func isExternalManifest(name string) bool {
	switch strings.TrimSuffix(name, ".tmpl") {
	case ".chezmoiexternals", ".chezmoiexternal.json", ".chezmoiexternal.jsonc",
		".chezmoiexternal.toml", ".chezmoiexternal.yaml", ".chezmoiexternal.yml":
		return true
	default:
		return false
	}
}
