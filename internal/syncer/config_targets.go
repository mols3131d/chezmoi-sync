package syncer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The active config can be a symlink into either tree. Check the actual
// write target before preflight and again after rendering each file.
func (c Client) checkConfigTargets(items []Change) error {
	raw, err := c.staticTemplate("{{ .chezmoi.configFile }}", nil)
	if err != nil {
		return err
	}
	active := string(raw)
	if !filepath.IsAbs(active) {
		return errors.New("cannot identify the active chezmoi configuration")
	}
	configInfo, err := os.Stat(active)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if os.IsNotExist(err) {
		if _, linkErr := os.Lstat(active); !os.IsNotExist(linkErr) {
			return errors.New("cannot resolve the active chezmoi configuration")
		}
	}
	searchDirs, err := configSearchDirs(active)
	if err != nil {
		return err
	}
	for _, item := range items {
		path := item.writeTarget()
		match := strings.EqualFold(filepath.Clean(path), filepath.Clean(active))
		if !match && item.Action == deploy {
			match, err = changesConfigSearch(path, searchDirs)
			if err != nil {
				return err
			}
		}
		if !match && configInfo != nil {
			info, err := os.Stat(path)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			match = info != nil && os.SameFile(configInfo, info)
		}
		if match {
			return fmt.Errorf("%q: review required for changes to the chezmoi config", item.Path)
		}
	}
	return nil
}

// A previously absent file can change the config on the next invocation.
// Check the active directory and chezmoi's XDG search locations, including
// aliases, without treating every directory named "chezmoi" as a config root.
func changesConfigSearch(path string, dirs []string) (bool, error) {
	for _, dir := range dirs {
		// A regular file at any required directory blocks future
		// discovery, including status and recovery.
		for p := dir; p != filepath.Dir(p); p = filepath.Dir(p) {
			if strings.EqualFold(filepath.Base(path), filepath.Base(p)) {
				if match, err := sameConfigDir(path, p); match || err != nil {
					return match, err
				}
			}
		}
		// A directory with a config filename can also break discovery.
		for p := filepath.Clean(path); p != filepath.Dir(p); p = filepath.Dir(p) {
			switch strings.ToLower(filepath.Base(p)) {
			case "chezmoi.json", "chezmoi.jsonc", "chezmoi.yaml", "chezmoi.yml", "chezmoi.toml":
				if match, err := sameConfigDir(filepath.Dir(p), dir); match || err != nil {
					return match, err
				}
			}
		}
	}
	return false, nil
}

func configSearchDirs(active string) ([]string, error) {
	dirs := []string{filepath.Dir(active)}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	search := os.Getenv("XDG_CONFIG_DIRS")
	if search == "" {
		search = filepath.Join("/", "etc", "xdg")
	}
	for _, base := range append([]string{configHome}, filepath.SplitList(search)...) {
		base = filepath.ToSlash(filepath.Clean(base))
		if base == "~" || strings.HasPrefix(base, "~/") {
			base = filepath.Join(home, strings.TrimPrefix(base, "~"))
		}
		root, err := filepath.Abs(base)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, filepath.Join(root, "chezmoi"))
	}
	for i, dir := range dirs {
		resolved, err := resolveConfigDir(dir)
		if err != nil {
			return nil, fmt.Errorf("resolve chezmoi configuration directory: %w", err)
		}
		dirs[i] = resolved
	}
	return dirs, nil
}

// A dangling directory symlink can point at the very name about to be
// created. Resolve each link before comparing missing components. Keep
// relative link targets relative to the directory that contains the link.
func resolveConfigDir(path string) (string, error) {
	volume := filepath.VolumeName(path)
	dir := volume + string(filepath.Separator)
	parts := strings.Split(filepath.ToSlash(path[len(volume):]), "/")
	links := 0
	for len(parts) > 0 {
		part := parts[0]
		parts = parts[1:]
		if part == "" || part == "." {
			continue
		}
		next := filepath.Join(dir, part)
		info, err := os.Lstat(next)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if info == nil || info.Mode()&os.ModeSymlink == 0 {
			dir = next
			continue
		}
		links++
		if links > 255 {
			return "", errors.New("too many symbolic links")
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			volume := filepath.VolumeName(target)
			dir = volume + string(filepath.Separator)
			target = target[len(volume):]
		}
		parts = append(strings.Split(filepath.ToSlash(target), "/"), parts...)
	}
	return dir, nil
}

// Compare existing ancestors when a matching suffix has yet to be created.
func sameConfigDir(target, config string) (bool, error) {
	for {
		if strings.EqualFold(target, config) {
			return true, nil
		}
		a, err := os.Stat(target)
		if err != nil && !os.IsNotExist(err) {
			return false, err
		}
		b, err := os.Stat(config)
		if err != nil && !os.IsNotExist(err) {
			return false, err
		}
		if os.IsNotExist(err) {
			if _, err := os.Lstat(config); !os.IsNotExist(err) {
				return false, errors.New("cannot resolve the chezmoi configuration directory")
			}
		}
		if a != nil || b != nil {
			return a != nil && b != nil && os.SameFile(a, b), nil
		}
		if !strings.EqualFold(filepath.Base(target), filepath.Base(config)) ||
			filepath.Dir(target) == target || filepath.Dir(config) == config {
			return false, nil
		}
		target, config = filepath.Dir(target), filepath.Dir(config)
	}
}
