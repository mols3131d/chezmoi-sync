package syncer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func shortToken() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validHexDigest(h string) bool {
	if len(h) != 64 || strings.ToLower(h) != h {
		return false
	}
	_, err := hex.DecodeString(h)
	return err == nil
}

// Blobs are only written in a private, unpublished staging directory.
// Identical file contents and link targets share one blob per snapshot.
func writeBlob(blobDir, hash string, data []byte) error {
	if blobDir == "" {
		return nil
	}
	if !validHexDigest(hash) {
		return errors.New("invalid blob digest")
	}
	if err := checkPrivate(blobDir, true); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(blobDir, hash), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		// verifyManifestBlobs reopens and checks every distinct blob before publication.
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func checkPrivate(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
		return fmt.Errorf("unexpected snapshot entry type at %q", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("snapshot path %q must be private", path)
	}
	return nil
}

func readVerifiedBlob(blobDir, hash string) ([]byte, error) {
	if !validHexDigest(hash) {
		return nil, fmt.Errorf("invalid blob digest %q", hash)
	}
	if err := checkPrivate(blobDir, true); err != nil {
		return nil, err
	}
	path := filepath.Join(blobDir, hash)
	if err := checkPrivate(path, false); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if digest(data) != hash {
		return nil, fmt.Errorf("snapshot blob %s failed digest verification", hash[:12])
	}
	return data, nil
}

func snapshotPath(path string) bool {
	if !fs.ValidPath(path) || path == "." || !filepath.IsLocal(filepath.FromSlash(path)) ||
		filepath.ToSlash(path) != path || reserved(path) || strings.ContainsAny(path, "\x00\r\n") {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func validFileSnap(s fileSnap, home bool) bool {
	if s.Mode != s.Mode.Perm() {
		return false
	}
	switch s.Kind {
	case "absent":
		return s.Mode == 0 && s.SHA256 == ""
	case "symlink":
		return home && validHexDigest(s.SHA256)
	case "file":
		return validHexDigest(s.SHA256)
	default:
		return false
	}
}

func validSnapshotBaseline(raw string) bool {
	if raw == "" {
		return true
	}
	var base entry
	return json.Unmarshal([]byte(raw), &base) == nil && base.Type != ""
}

// The manifest controls writes to two different trees. Validate all file
// names and their parent set, even when no blob needs to be read.
func (m snapshotManifest) validate() error {
	if m.Version != snapshotVersion || len(m.Entries) == 0 || m.ID == "" ||
		!filepath.IsAbs(m.HomeRoot) || !filepath.IsAbs(m.Checkout) ||
		(m.Status != snapStatusInProgress && m.Status != snapStatusComplete) {
		return errors.New("unsupported or incomplete snapshot manifest")
	}
	parents := make(map[string]bool)
	sources := make(map[string]bool)
	for path, e := range m.Entries {
		if e.Path != path || !snapshotPath(path) || !snapshotPath(e.Source.RelPath) ||
			sources[e.Source.RelPath] || e.PostSource.RelPath != e.Source.RelPath {
			return fmt.Errorf("invalid snapshot entry path or mapping %q", path)
		}
		sources[e.Source.RelPath] = true
		if !validFileSnap(e.Home, true) || !validFileSnap(e.PostHome, true) ||
			!validFileSnap(e.Source, false) || !validFileSnap(e.PostSource, false) ||
			(m.ID != activeDir && e.Source.Kind != "file") || !validSnapshotBaseline(e.Baseline) {
			return fmt.Errorf("%q: invalid snapshot metadata", path)
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			parents[filepath.ToSlash(dir)] = true
		}
	}
	for path, d := range m.Dirs {
		if !parents[path] || d.Created && d.Present || d.Mode != d.Mode.Perm() || !validSnapshotBaseline(d.Baseline) {
			return fmt.Errorf("invalid snapshot parent %q", path)
		}
		delete(parents, path)
	}
	if len(parents) > 0 {
		return fmt.Errorf("missing snapshot parent %q", slices.Sorted(maps.Keys(parents))[0])
	}
	for _, path := range m.Paths {
		if _, ok := m.Entries[path]; !ok {
			return fmt.Errorf("invalid planned path %q", path)
		}
	}
	return nil
}

func verifyManifestBlobs(bundleDir string, m snapshotManifest) error {
	if err := checkPrivate(bundleDir, true); err != nil {
		return err
	}
	if err := m.validate(); err != nil {
		return err
	}
	bdir := filepath.Join(bundleDir, blobsDir)
	if err := checkPrivate(bdir, true); err != nil {
		return err
	}
	checked := make(map[string]bool)
	for _, path := range slices.Sorted(maps.Keys(m.Entries)) {
		e := m.Entries[path]
		for _, s := range []*fileSnap{&e.Home, &e.Source} {
			if s.Kind == "absent" || s.Kind == "file" && checked[s.SHA256] {
				continue
			}
			data, err := readVerifiedBlob(bdir, s.SHA256)
			if err != nil {
				return fmt.Errorf("%q: %w", path, err)
			}
			if s.Kind == "symlink" {
				if len(data) == 0 || bytes.IndexByte(data, 0) >= 0 {
					return fmt.Errorf("%q: invalid link target", path)
				}
				s.Link = string(data)
			}
			checked[s.SHA256] = true
		}
		m.Entries[path] = e
	}
	return nil
}

func writeManifestAtomic(dir string, m snapshotManifest) error {
	if err := checkPrivate(dir, true); err != nil {
		return err
	}
	tok, err := shortToken()
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "tmp-manifest-"+tok)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(m); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, manifestFile))
}

func readManifest(dir string) (snapshotManifest, error) {
	var m snapshotManifest
	if err := checkPrivate(dir, true); err != nil {
		return m, err
	}
	path := filepath.Join(dir, manifestFile)
	if err := checkPrivate(path, false); err != nil {
		return m, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil || m.ID != filepath.Base(dir) {
		return m, fmt.Errorf("corrupted snapshot manifest in %q", filepath.Base(dir))
	}
	return m, m.validate()
}
