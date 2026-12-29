package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

var errUnmanaged = errors.New("expected a managed home file")

// dump-config reports the configured source. source-path without
// targets resolves .chezmoiroot before loading any external entries.
func (c Client) sourcePath() (string, error) {
	source, err := c.output("source-path")
	if err != nil {
		return "", err
	}
	root := strings.TrimRight(string(source), "\r\n")
	if !filepath.IsAbs(root) {
		return "", errors.New("expected an absolute chezmoi source path")
	}
	return root, nil
}

// Filter before asking for status. Even a dry run of an ordinary-looking
// modify_ file can run a script. An empty target list would evaluate everything.
func (c Client) selectedStatus(cfg config, selected map[string]bool) (map[string]managedFile, map[string]string, error) {
	inventory, err := c.inspectSource()
	if err != nil {
		return nil, nil, err
	}
	var files, deferred map[string]managedFile
	if err := c.decode(&files, "managed", "--path-style=all", "--format=json", "--exclude=dirs"); err != nil {
		return nil, nil, err
	}
	if err := c.checkInventory(cfg.DestDir, inventory, files, selected); err != nil {
		return nil, nil, err
	}
	for path := range cfg.pending {
		if files == nil {
			files = make(map[string]managedFile)
		}
		files[path] = managedFile{Absolute: filepath.Join(cfg.DestDir, path)}
	}
	for path := range selected {
		if _, ok := files[path]; !ok {
			return nil, nil, fmt.Errorf("%w: %q", errUnmanaged, path)
		}
	}
	if err := c.decode(&deferred, "managed", "--path-style=all", "--format=json", "--exclude=dirs", "--include=externals,encrypted"); err != nil {
		return nil, nil, err
	}

	statuses := make(map[string]string)
	// Managed and targeted status can both omit changes. Templates can
	// depend on the command or its arguments, including in removal rules.
	// Never issue a blanket status for a selection or a deferred writer.
	fullStatus := len(selected) == 0 && c.canReadFullStatus(cfg, inventory, files)
	if len(selected) == 0 && !fullStatus && (len(inventory.ignore.dynamic) > 0 || inventory.removals) {
		return nil, nil, errors.New("cannot confirm a full listing with ignore or removal rules and deferred paths; select paths explicitly")
	}
	var targets []string
	size := 0
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if len(selected) > 0 && !selected[path] {
			continue
		}
		file := files[path]
		if cfg.pending[path] {
			statuses[path] = "??"
			continue
		}
		if reserved(path) {
			return nil, nil, fmt.Errorf("%q is reserved for sync state", path)
		}
		if !filepath.IsLocal(path) || strings.ContainsAny(path, "\r\n") ||
			filepath.Clean(file.Absolute) != filepath.Join(cfg.DestDir, path) {
			return nil, nil, fmt.Errorf("invalid managed path %q", path)
		}
		if _, skip := deferred[path]; skip || inventory.special(file.SourceAbsolute) ||
			(len(selected) == 0 && !fullStatus && strings.HasSuffix(file.SourceAbsolute, ".tmpl")) {
			statuses[path] = "??"
			continue
		}
		// Bound command lines for large selections on Windows.
		if len(targets) > 0 && size+len(file.Absolute) > 24000 {
			if err := c.readStatus(targets, statuses); err != nil {
				return files, statuses, err
			}
			targets, size = targets[:0], 0
		}
		targets = append(targets, file.Absolute)
		size += len(file.Absolute) + 3
	}
	if len(targets) > 0 {
		if err := c.readStatus(targets, statuses); err != nil {
			return files, statuses, err
		}
	}
	if fullStatus {
		all := make(map[string]string)
		if err := c.readStatus(nil, all); err != nil {
			// A refresh can still report changes from completed groups.
			return files, statuses, err
		}
		// Any disagreement prevents automatic writes, even when a
		// template varies with the arguments of the same command.
		for path, status := range statuses {
			if all[path] != status {
				statuses[path] = "??"
			}
		}
		for path, status := range all {
			if statuses[path] != status {
				statuses[path] = "??"
			}
			if files == nil {
				files = make(map[string]managedFile)
			}
			if _, ok := files[path]; !ok {
				files[path] = managedFile{Absolute: filepath.Join(cfg.DestDir, path)}
			}
		}
	}
	return files, statuses, nil
}

type sourceInventory struct {
	creates, externalDirs map[string]bool
	ignore                directoryIgnores
	modifiers             []string
	removals              bool
}

// A static exclusion can make a special entry irrelevant. A visible
// modifier or external checkout always takes precedence over that inference.
func (c Client) canReadFullStatus(cfg config, inventory sourceInventory, files map[string]managedFile) bool {
	if len(cfg.pending) > 0 {
		return false
	}
	for _, file := range files {
		if inventory.special(file.SourceAbsolute) {
			return false
		}
	}
	for _, active := range inventory.externalDirs {
		if active {
			return false
		}
	}
	for _, source := range inventory.modifiers {
		target, err := c.relativeTarget(cfg.DestDir, source)
		if err != nil || !inventory.ignore.matchesTarget(target) {
			return false
		}
	}
	return true
}

// managed --include=externals does not list ordinary files in an
// external_ directory. Their source tree can be a separate checkout.
func (s sourceInventory) special(source string) bool {
	if strings.HasPrefix(filepath.Base(source), "modify_") {
		return true
	}
	return s.inExternalDir(source)
}

func (s sourceInventory) inExternalDir(source string) bool {
	for dir := filepath.Dir(source); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, external := s.externalDirs[dir]; external {
			return true
		}
	}
	return false
}

// chezmoi 2.75 managed silently returns a prefix of the inventory if
// create_ cannot read its destination. Verify that every create_ source
// was visited or explicitly ignored before trusting a complete listing.
func (c Client) checkInventory(home string, inventory sourceInventory, files map[string]managedFile, selected map[string]bool) error {
	creates := inventory.creates
	if len(creates) == 0 {
		return nil
	}
	// A selection entirely present in the listing needs no later entries.
	complete := len(selected) > 0
	for path := range selected {
		if _, ok := files[path]; !ok {
			complete = false
			break
		}
	}
	if complete {
		return nil
	}
	for _, file := range files {
		delete(creates, filepath.Clean(file.SourceAbsolute))
	}
	// A template can change its answer between managed and ignored.
	// Only a static rule establishes why a create_ entry is absent.
	for _, source := range slices.Sorted(maps.Keys(creates)) {
		rel, err := c.relativeTarget(home, source)
		if err != nil {
			return err
		}
		if !inventory.ignore.matchesTarget(rel) {
			return fmt.Errorf("incomplete managed file list; check the create target %q", rel)
		}
	}
	return nil
}

func (c Client) relativeTarget(home, source string) (string, error) {
	target, err := c.output("target-path", "--", source)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(home, strings.TrimRight(string(target), "\r\n"))
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("unexpected target outside home")
	}
	return filepath.ToSlash(rel), nil
}

func (c Client) readStatus(targets []string, statuses map[string]string) error {
	args := []string{"status", "--path-style=relative", "--exclude=dirs,encrypted,externals", "--recursive=false", "--"}
	raw, err := c.output(append(args, targets...)...)
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if len(line) < 4 || line[2] != ' ' || !utf8.ValidString(line) || !filepath.IsLocal(line[3:]) {
			return errors.New("unexpected chezmoi status output")
		}
		path := filepath.ToSlash(line[3:])
		if _, exists := statuses[path]; exists {
			return fmt.Errorf("duplicate status for %q", path)
		}
		statuses[path] = line[:2]
	}
	return nil
}

// chezmoi loads archives while discovering managed entries, even with
// --exclude=externals and --refresh-externals=never. Check static manifests
// before discovery, using chezmoi's format readers without rendering the file.
func (c Client) inspectSource() (sourceInventory, error) {
	root, err := c.sourcePath()
	if err != nil {
		return sourceInventory{}, err
	}
	source := os.DirFS(root)
	inventory := sourceInventory{creates: make(map[string]bool), externalDirs: make(map[string]bool)}
	err = fs.WalkDir(source, ".", func(path string, d fs.DirEntry, err error) error {
		if path == "." && os.IsNotExist(err) {
			return nil // An absent effective source has no managed files.
		}
		if err != nil {
			return err
		}
		inside := strings.Contains("/"+path, "/.chezmoiexternals/")
		if d.IsDir() {
			switch {
			case path == "." || d.Name() == ".chezmoiexternals":
				return nil
			case strings.HasPrefix(d.Name(), "."):
				return fs.SkipDir
			case !inside && strings.HasPrefix(strings.TrimPrefix(d.Name(), "remove_"), "external_"):
				// Under external_ directories chezmoi treats names literally.
				inventory.externalDirs[filepath.Join(root, path)] = !inventory.ignore.matchesTarget(targetDirectory(path))
				return fs.SkipDir
			case !inside && inventory.ignore.matchesTarget(targetDirectory(path)):
				return fs.SkipDir
			}
			return nil
		}
		if !inside && (d.Name() == ".chezmoiignore" || d.Name() == ".chezmoiignore.tmpl") {
			return inventory.ignore.add(source, path, d)
		}
		if !inside && (d.Name() == ".chezmoiremove" || d.Name() == ".chezmoiremove.tmpl") {
			inventory.removals = true
			return nil
		}
		if !inside && strings.HasPrefix(d.Name(), "create_") {
			inventory.creates[filepath.Join(root, path)] = true
			return nil
		}
		if !inside && strings.HasPrefix(d.Name(), "modify_") {
			inventory.modifiers = append(inventory.modifiers, filepath.Join(root, path))
			return nil
		}
		// Match chezmoi's two discovery rules. A standalone manifest has
		// an exact name. Inside .chezmoiexternals, dotfiles are ignored.
		name := strings.TrimSuffix(d.Name(), ".tmpl")
		ext := filepath.Ext(name)
		parser := manifestParser(ext)
		switch {
		case d.Name() == ".chezmoiexternals":
			return fmt.Errorf("expected an external manifest directory %q", path)
		case inside:
			if strings.HasPrefix(d.Name(), ".") {
				return nil
			}
		case parser == "" || name != ".chezmoiexternal"+ext:
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("expected regular external manifest %q", path)
		}
		if parser == "" {
			return fmt.Errorf("unrecognized external manifest %q", path)
		}
		return c.checkManifest(source, path, parser)
	})
	return inventory, err
}

func manifestParser(ext string) string {
	switch ext {
	case ".toml":
		return "fromToml"
	case ".json":
		return "fromJson"
	case ".jsonc":
		return "fromJsonc"
	case ".yaml", ".yml":
		return "fromYaml"
	default:
		return ""
	}
}

func (c Client) checkManifest(source fs.FS, path, parser string) error {
	data, err := fs.ReadFile(source, path)
	if err != nil {
		return err
	}
	// Even without a .tmpl suffix, chezmoi processes directives and templates.
	if bytes.Contains(data, []byte("{{")) || bytes.Contains(data, []byte("chezmoi:template:")) {
		return fmt.Errorf("templated external manifest %q needs review before discovery", path)
	}
	var entries map[string]map[string]any
	template := fmt.Sprintf("{{ .chezmoi.stdin | %s | toJson }}", parser)
	raw, err := c.staticTemplate(template, data)
	if err != nil {
		return fmt.Errorf("check external manifest %q: %w", path, err)
	}
	if json.Unmarshal(raw, &entries) != nil {
		return fmt.Errorf("invalid external manifest %q", path)
	}
	for _, entry := range entries {
		supported := false
		for key, kind := range entry {
			if !strings.EqualFold(key, "type") {
				continue
			}
			if supported || (kind != "file" && kind != "git-repo") {
				return fmt.Errorf("unsupported type in external manifest %q; review before discovery", path)
			}
			supported = true
		}
		if !supported {
			return fmt.Errorf("missing type in external manifest %q", path)
		}
	}
	return nil
}
