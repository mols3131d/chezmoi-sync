package syncer

import (
	"bytes"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Asking chezmoi for "ignored" would load external archives first. During
// the preflight walk, only prune directories covered by static ignore rules.
// Dynamic rules might re-include a directory for a different command.
type directoryIgnores struct {
	ignore, keep []string
	dynamic      []string
}

var ignoreComment = regexp.MustCompile(`(^|\s+)#.*$`)

func (rules *directoryIgnores) add(source fs.FS, name string, file fs.DirEntry) error {
	parent := targetDirectory(path.Dir(name))
	if !file.Type().IsRegular() {
		rules.dynamic = append(rules.dynamic, parent)
		return nil
	}
	raw, err := fs.ReadFile(source, name)
	if err != nil {
		return err
	}
	if bytes.Contains(raw, []byte("{{")) || bytes.Contains(raw, []byte("chezmoi:template:")) {
		rules.dynamic = append(rules.dynamic, parent)
		return nil
	}
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(ignoreComment.ReplaceAllString(strings.TrimSuffix(line, "\n"), ""))
		if line == "" {
			continue
		}
		if pattern, keep := strings.CutPrefix(line, "!"); keep {
			rules.keep = append(rules.keep, path.Join(parent, pattern))
		} else {
			rules.ignore = append(rules.ignore, path.Join(parent, line))
		}
	}
	return nil
}

func (rules directoryIgnores) matchesTarget(target string) bool {
	if len(rules.ignore)+len(rules.keep) == 0 {
		return false
	}
	// A nested rule is relative to its own target directory. It cannot
	// re-include siblings unless the directory itself contains a glob.
	for _, parent := range rules.dynamic {
		if parent == "." || strings.ContainsAny(parent, "*?[{\\") ||
			target == parent || strings.HasPrefix(target, parent+"/") {
			return false
		}
	}
	// Explicit exceptions take priority regardless of line order.
	for _, pattern := range rules.keep {
		if match, err := doublestar.Match(pattern, target); err != nil || match {
			return false
		}
	}
	for _, pattern := range rules.ignore {
		if match, err := doublestar.Match(pattern, target); err == nil && match {
			return true
		}
	}
	return len(rules.ignore) == 0 && len(rules.dynamic) == 0
}

// chezmoi 2.75 matches ignore patterns against destination names, after
// stripping directory attributes in order. A literal_ prefix ends parsing.
func targetDirectory(dir string) string {
	parts := strings.Split(dir, "/")
	for i, part := range parts {
		for _, prefix := range []string{"remove_", "external_", "exact_", "private_", "readonly_"} {
			part = strings.TrimPrefix(part, prefix)
		}
		if rest, dot := strings.CutPrefix(part, "dot_"); dot {
			parts[i] = "." + rest
		} else {
			parts[i] = strings.TrimPrefix(part, "literal_")
		}
	}
	return strings.Join(parts, "/")
}
