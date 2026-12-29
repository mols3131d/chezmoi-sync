package syncer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// No command in the private workspace may inherit a live source, hooks,
// Git automation or entryState database. Only the final apply sees the
// real destination parent.
func privateWriter(dir, destination string, mask os.FileMode) (Client, string, error) {
	src := filepath.Join(dir, "source")
	if err := os.MkdirAll(src, 0o700); err != nil {
		return Client{}, "", err
	}
	conf := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(conf, fmt.Appendf(nil, "umask = %d\n", mask.Perm()), 0o600); err != nil {
		return Client{}, "", err
	}
	return Client{flags: []string{
		"--config=" + conf, "--source=" + src, "--working-tree=" + src,
		"--destination=" + destination, "--persistent-state=" + filepath.Join(dir, "state"),
		"--cache=" + filepath.Join(dir, "cache"), "--mode=file",
	}}, src, nil
}

// Give re-add just one ordinary file under a neutral name. An exact_
// ancestor can otherwise cause it to process unselected siblings.
func captureIsolated(dir string, cfg config, item Change, scanned []byte) error {
	home := filepath.Join(dir, "home")
	c, src, err := privateWriter(dir, home, cfg.Umask)
	if err != nil {
		return err
	}
	original, hash, err := readFile(item.file.SourceAbsolute)
	if err != nil {
		return err
	}
	if hash != item.target {
		return errChanged
	}
	if err := os.Mkdir(home, 0o700); err != nil {
		return err
	}
	target := filepath.Join(home, "item")
	if err := os.WriteFile(target, scanned, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(target, item.homeMode); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(src, "empty_item"), original, 0o600); err != nil {
		return err
	}
	if _, err := c.run(cfg.journal.lock, "re-add", "--recursive=false", "--", target); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	// chezmoi 2.75 drops a nonempty whitespace-only source during
	// re-add. The planner accepts it only for an existing empty_ file.
	// In that case publish the checked literal, never the deletion.
	if len(entries) == 0 && len(scanned) > 0 && len(bytes.TrimSpace(scanned)) == 0 {
		return nil
	}
	if len(entries) != 1 {
		return errors.New("re-add did not produce one source file")
	}
	_, hash, err = readFile(filepath.Join(src, entries[0].Name()))
	if err != nil {
		return err
	}
	if hash != item.home {
		return errors.New("re-add did not preserve the scanned bytes")
	}
	return nil
}

// Windows chezmoi writes in place. Applying to the live file would either
// fail against our open guard or require dropping protection for the write.
// Give apply a copy of the planned original and its own conflict baseline.
func stageOriginal(work, path string, before entry) (string, error) {
	data, hash, err := readFile(path)
	if err != nil {
		return "", err
	}
	if hash != before.ContentsSHA256 {
		return "", errChanged
	}
	parent := filepath.Join(work, "destination")
	if err := os.Mkdir(parent, 0o700); err != nil {
		return "", err
	}
	staged := filepath.Join(parent, filepath.Base(path))
	if err := os.WriteFile(staged, data, before.Mode.Perm()); err != nil {
		return "", err
	}
	return staged, nil
}

// Construct a literal one-file source. An executable entry starts with
// 0777 permissions. Masking off its unwanted bits also represents modes
// stricter than the process's default or the private_ attribute.
func prepareInstallation(dir, path string, cfg config, item Change, data []byte, mode os.FileMode, before entry) (Client, error) {
	name := filepath.Base(path)
	// literal_ escapes prefixes but not the template suffix. Reject it
	// before even asking dump to read a candidate.
	if strings.HasSuffix(name, ".tmpl") {
		return Client{}, errors.New("cannot install a literal .tmpl filename; review required")
	}
	if item.Action == capture {
		if err := captureIsolated(filepath.Join(dir, "capture"), cfg, item, data); err != nil {
			return Client{}, err
		}
	}
	c, src, err := privateWriter(filepath.Join(dir, "install"), filepath.Dir(path), 0o777&^mode.Perm())
	if err != nil {
		return Client{}, err
	}
	if err := os.WriteFile(filepath.Join(src, "empty_executable_literal_"+name), data, 0o600); err != nil {
		return Client{}, err
	}
	var entries map[string]targetEntry
	if err := c.decode(&entries, "dump", "--format=json"); err != nil {
		return Client{}, err
	}
	out := entries[name]
	if len(entries) != 1 || out.Type != "file" || !sameFileMode(out.Perm, mode) || out.Contents != string(data) {
		return Client{}, errors.New("cannot install the exact checked name, contents and permissions; review required")
	}
	// An absent record is not a deletion baseline. Pin absence explicitly
	// so a file created after planning causes an apply conflict.
	value := `{"type":"remove"}`
	if before.ContentsSHA256 != "" {
		encoded, err := json.Marshal(before)
		if err != nil {
			return Client{}, err
		}
		value = string(encoded)
	}
	_, err = c.run(cfg.journal.lock, "state", "set", "--bucket=entryState",
		"--key="+filepath.ToSlash(path), "--value="+value)
	return c, err
}

func (c Client) recheckInstallation(cfg config, item Change) error {
	current, err := c.config()
	if err != nil {
		return err
	}
	if current.DestDir != cfg.DestDir || current.WorkingTree != cfg.WorkingTree ||
		current.SourceDir != cfg.SourceDir || current.Umask != cfg.Umask {
		return fmt.Errorf("configuration: %w", errChanged)
	}
	if err := c.checkConfigTargets([]Change{item}); err != nil {
		return err
	}
	if _, err := c.candidate(cfg, item); err != nil {
		return err
	}
	if err := c.checkMapping(item); err != nil {
		return err
	}
	if err := c.checkOriginalBaseline(item); err != nil {
		return err
	}
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	return item.parents.check(item.writeRoot(cfg))
}

func (c Client) checkOriginalBaseline(item Change) error {
	state, err := c.baselines()
	if err != nil {
		return err
	}
	old, ok := state[filepath.ToSlash(item.file.Absolute)]
	if (item.base != nil) != ok || (ok && old != *item.base) {
		return fmt.Errorf("baseline: %w", errChanged)
	}
	return nil
}

// Check what a temporary file created in this parent actually inherits
// before letting chezmoi install a replacement there.
func checkInstallMetadata(dir *os.Root, stage string, previous os.FileInfo) error {
	probe, err := dir.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = checkFileMetadata(probe)
	if err == nil && previous != nil {
		err = checkReplacementOwner(dir, stage, previous)
	}
	return errors.Join(err, probe.Close(), dir.Remove(stage))
}

func installGuard(dir *os.Root, path string, before entry, stage string) (*os.File, error) {
	name := filepath.Base(path)
	info, err := dir.Lstat(name)
	if before.ContentsSHA256 == "" {
		if !os.IsNotExist(err) {
			return nil, errChanged
		}
		return nil, checkInstallMetadata(dir, stage, nil)
	}
	if err != nil || !info.Mode().IsRegular() || !sameFileMode(info.Mode(), before.Mode) {
		return nil, errChanged
	}
	if err := checkReplacementMetadata(path); err != nil {
		return nil, err
	}
	if err := checkInstallMetadata(dir, stage, info); err != nil {
		return nil, err
	}
	guard, err := openGuardedFile(dir, name)
	if err != nil {
		if leaseUnavailable(dir, err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot guard against concurrent writes: %w", err)
	}
	held, err := guard.Stat()
	if err != nil || !os.SameFile(held, info) {
		guard.Close()
		return nil, errChanged
	}
	if err := checkGuardedOriginal(guard, info); err != nil {
		guard.Close()
		return nil, err
	}
	return guard, nil
}

// Roll back only when the private apply database identifies the current
// bytes as its own output. Never roll back over a later editor save.
func (c Client) rollbackCapture(cfg config, item Change, writer Client, dir *os.Root, actual entry) error {
	if err := writer.checkBaseline(item.writeTarget(), actual); err != nil {
		return err
	}
	if err := c.checkOriginalBaseline(item); err != nil {
		return err
	}
	if err := c.checkMapping(item); err != nil {
		return err
	}
	snapshot := cfg.journal.snapshot
	saved := snapshot.manifest.Entries[item.Path]
	if saved.Source.SHA256 != item.target || !sameFileMode(saved.Source.Mode, item.sourceMode) {
		return errChanged
	}
	data, err := readVerifiedBlob(filepath.Join(snapshot.dir, blobsDir), saved.Source.SHA256)
	if err != nil {
		return err
	}
	path := item.writeTarget()
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	if err := item.parents.check(cfg.checkout); err != nil {
		return err
	}
	if err := checkReplacementMetadata(path); err != nil {
		return err
	}
	if _, hash, err := readFile(path); err != nil || hash != actual.ContentsSHA256 {
		return errChanged
	}
	// The real baseline has not yet been written.
	if err := writeFileAtomic(dir, filepath.Base(path), data, saved.Source.Mode); err != nil {
		return err
	}
	if _, hash, err := readFile(path); err != nil || hash != item.target {
		return errChanged
	}
	return c.checkOriginalBaseline(item)
}

func (c Client) applyLiteral(lock *os.File, path string) error {
	_, err := c.run(lock, "apply", "--error-on-conflict", "--recursive=false", "--include=files", "--", path)
	return err
}

// From apply onward even a failed command may have written the file.
// Retain its journal until the installed bytes and real baseline agree.
func (c Client) installChecked(cfg config, item Change, writer Client, applyPath string, dir *os.Root, mode os.FileMode, guard *os.File) error {
	path := item.writeTarget()
	var before os.FileInfo
	if guard != nil {
		info, err := dir.Lstat(filepath.Base(path))
		if err != nil {
			return err
		}
		if err := checkGuardedOriginal(guard, info); err != nil {
			return err
		}
		before = info
	}
	if err := writer.applyLiteral(cfg.journal.lock, applyPath); err != nil {
		return err
	}
	if guard != nil {
		if err := checkGuardedOriginal(guard, before); err != nil {
			return err
		}
	}
	// chezmoi returns slash-separated paths even on Windows.
	if filepath.Clean(applyPath) != filepath.Clean(path) {
		data, hash, err := readFile(applyPath)
		if err != nil {
			return err
		}
		if hash != cfg.journal.current.Expected.ContentsSHA256 {
			return fmt.Errorf("private apply output: %w", errChanged)
		}
		if err := c.recheckInstallation(cfg, item); err != nil {
			return err
		}
		name := filepath.Base(path)
		current, err := dir.Lstat(name)
		if err != nil || before == nil || !os.SameFile(before, current) {
			return errChanged
		}
		if err := writeFileAtomic(dir, name, data, mode); err != nil {
			return err
		}
	}
	if err := cfg.checkRoots(); err != nil {
		return err
	}
	if err := item.parents.check(item.writeRoot(cfg)); err != nil {
		return err
	}
	if err := c.checkMapping(item); err != nil {
		return err
	}
	info, err := dir.Lstat(filepath.Base(path))
	if err != nil || !info.Mode().IsRegular() || !sameFileMode(info.Mode(), mode) {
		return fmt.Errorf("installed permissions: %w", errChanged)
	}
	_, hash, err := readFile(path)
	if err != nil {
		return err
	}
	r := cfg.journal.current
	if hash != r.Expected.ContentsSHA256 {
		if item.Action == capture {
			actual := entry{Type: "file", ContentsSHA256: hash, Mode: mode}
			if err := c.rollbackCapture(cfg, item, writer, dir, actual); err != nil {
				return fmt.Errorf("source mismatch, cannot safely roll back: %w", err)
			}
			return fmt.Errorf("source mismatch, rolled back: %w", errChanged)
		}
		return errChanged
	}
	if err := c.checkOriginalBaseline(item); err != nil {
		return err
	}
	if err := c.recordWrite(cfg, item.file.Absolute, r.Expected); err != nil {
		return err
	}
	return c.verifyWrite(item, r.SourceMode)
}
