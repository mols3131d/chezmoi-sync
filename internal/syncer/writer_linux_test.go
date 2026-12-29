package syncer

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPublishRefusesInheritedACL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	// Linux POSIX ACL xattr format v2. The mask grants a named user
	// a read entry while the owning group has none, even under mode 0640.
	order := binary.LittleEndian
	acl := order.AppendUint32(nil, 2)
	for _, entry := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 7, ^uint32(0)},           // owner
		{2, 4, uint32(os.Geteuid())}, // valid even in a single-UID namespace
		{4, 0, ^uint32(0)},           // group
		{16, 4, ^uint32(0)},          // mask
		{32, 0, ^uint32(0)},          // other
	} {
		acl = order.AppendUint16(acl, entry.tag)
		acl = order.AppendUint16(acl, entry.perm)
		acl = order.AppendUint32(acl, entry.id)
	}
	if err := unix.Setxattr(dir, "system.posix_acl_default", acl, 0); errors.Is(err, unix.ENOTSUP) {
		t.Skip("filesystem does not support POSIX ACLs")
	} else if err != nil {
		t.Fatal(err)
	}
	err := checkGuard(t, testRoot(t, dir), path, 0o640)
	if err == nil || !strings.Contains(err.Error(), "ACL") {
		t.Errorf("expected inherited ACL rejection, got %v", err)
	}
	if _, err := unix.Getxattr(path, "system.posix_acl_access", nil); !errors.Is(err, unix.ENODATA) {
		t.Errorf("unexpected access ACL: %v", err)
	}
	expect(t, path, "before")
}

// Probe the idle file before opening a competing writer. Checking the
// result of installGuard itself would let a missing lease pass unnoticed.
func supportsReadLease(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var fs unix.Statfs_t
	if err := unix.Fstatfs(int(f.Fd()), &fs); err != nil {
		t.Fatal(err)
	}
	if fs.Type == unix.V9FS_MAGIC {
		return false // A guest lease cannot exclude host writers on WSL.
	}
	_, err = unix.FcntlInt(f.Fd(), unix.F_SETLEASE, unix.F_RDLCK)
	switch err {
	case nil:
		return true
	case unix.EOPNOTSUPP, unix.EINVAL, unix.ENOSYS, unix.EPERM:
		return false
	default:
		t.Fatalf("probe read lease on idle file: %v", err)
		return false
	}
}

func TestInstallGuardReadLease(t *testing.T) {
	dir := t.TempDir()
	root := testRoot(t, dir)
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	supported := supportsReadLease(t, path)
	before := entry{Type: "file", ContentsSHA256: digest([]byte("before")), Mode: 0o600}
	guard, err := installGuard(root, path, before, "stage")
	if err != nil {
		t.Fatal(err)
	}
	if guard != nil {
		lease, err := unix.FcntlInt(guard.Fd(), unix.F_GETLEASE, 0)
		guard.Close()
		if err != nil || lease != unix.F_RDLCK {
			t.Fatalf("expected a read lease, got %d (%v)", lease, err)
		}
	}
	if (guard != nil) != supported {
		t.Fatalf("read lease supported=%t, guard present=%t", supported, guard != nil)
	}

	// Falling back without a lease must not bypass the mode check.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkGuard(t, root, path, 0o600); !errors.Is(err, errChanged) {
		t.Fatalf("missed permission change: %v", err)
	}
	expect(t, path, "before")
}

func openTestWriter(t *testing.T, path string) *os.File {
	t.Helper()
	if !supportsReadLease(t, path) {
		t.Skip("writer exclusion requires a Linux read lease")
	}
	editor, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { editor.Close() })
	return editor
}

func setTestAttr(t *testing.T, path string) {
	t.Helper()
	err := unix.Setxattr(path, "user.test", []byte("note"), 0)
	if errors.Is(err, unix.ENOTSUP) {
		t.Skip("filesystem does not support user attributes")
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSyncPreservesLinuxMetadata(t *testing.T) {
	for _, action := range []string{deploy, capture} {
		for _, metadata := range []string{"special mode", "xattr"} {
			t.Run(action+"/"+metadata, func(t *testing.T) {
				f := setup(t)
				f.baseline(t, "example")
				from, to := filepath.Join(f.src, "example"), filepath.Join(f.dest, "example")
				if action == capture {
					from, to = to, from
				}
				put(t, from, "proposal\n")
				if metadata == "xattr" {
					setTestAttr(t, to)
				} else {
					info, err := os.Stat(to)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.Chmod(to, info.Mode()|os.ModeSticky); err != nil {
						t.Fatal(err)
					}
				}
				before, err := os.Stat(to)
				if err != nil {
					t.Fatal(err)
				}
				r, err := f.Run(Request{Command: "sync", Apply: true})
				if err == nil || r.Checked || len(r.Changes) != 1 || r.Changes[0].Action != review {
					t.Errorf("expected review before replacement, got %+v, %v", r, err)
				}
				after, err := os.Stat(to)
				if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() {
					t.Fatal("replaced file or changed permissions")
				}
				if metadata == "xattr" {
					buf := make([]byte, 4)
					if _, err := unix.Getxattr(to, "user.test", buf); err != nil || string(buf) != "note" {
						t.Fatal("lost user attribute")
					}
				} else if after.Mode()&os.ModeSticky == 0 {
					t.Fatal("lost sticky bit")
				}
				expect(t, to, "original\n")
				expect(t, from, "proposal\n")
			})
		}
	}
}

func TestPublishRefusesOpenWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	editor := openTestWriter(t, path)
	// Even a temporary rename would make the editor's file disappear.
	watch, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(watch)
	if _, err := unix.InotifyAddWatch(watch, path, unix.IN_MOVE_SELF|unix.IN_DELETE_SELF); err != nil {
		t.Fatal(err)
	}
	err = checkGuard(t, testRoot(t, dir), path, 0o600)
	if !errors.Is(err, unix.EAGAIN) {
		t.Fatalf("expected writer conflict, got %v", err)
	}
	if _, err := unix.Read(watch, make([]byte, unix.SizeofInotifyEvent)); !errors.Is(err, unix.EAGAIN) {
		t.Fatalf("original moved or deleted, inotify read returned %v", err)
	}
	expect(t, path, "before")
	if _, err := editor.WriteAt([]byte("edited"), 0); err != nil {
		t.Fatal(err)
	}
	expect(t, path, "edited")
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected staging files: %v (%v)", entries, err)
	}
}

func TestPublishPreservesGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	var original unix.Stat_t
	if err := unix.Stat(path, &original); err != nil {
		t.Fatal(err)
	}
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if group == int(original.Gid) || os.Chown(path, -1, group) != nil {
			continue
		}
		err := checkGuard(t, testRoot(t, dir), path, 0o600)
		if err == nil {
			t.Fatal("replaced a file with a different group")
		}
		var after unix.Stat_t
		if err := unix.Stat(path, &after); err != nil || int(after.Gid) != group || after.Ino != original.Ino {
			t.Fatal("lost group or original inode")
		}
		expect(t, path, "before")
		return
	}
	t.Skip("requires membership in another group")
}

func TestWriterGuardAfterRead(t *testing.T) {
	for _, change := range []string{"lease break", "chmod", "group", "xattr"} {
		t.Run(change, func(t *testing.T) {
			dir := t.TempDir()
			root := testRoot(t, dir)
			put(t, filepath.Join(dir, "file"), "before")
			if !supportsReadLease(t, filepath.Join(dir, "file")) {
				t.Skip("guard revalidation requires a Linux read lease")
			}

			if err := root.Chmod("file", 0o644); err != nil {
				t.Fatal(err)
			}
			observer, err := root.Open("file")
			if err != nil {
				t.Fatal(err)
			}
			defer observer.Close()
			guard, err := openGuardedFile(root, "file")
			if err != nil {
				t.Fatal(err)
			}
			defer guard.Close()
			initial, err := guard.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if err := checkGuardedOriginal(guard, initial); err != nil {
				t.Fatal(err)
			}
			if prior, err := io.ReadAll(guard); err != nil || string(prior) != "before" {
				t.Fatalf("reading original: %v", err)
			}
			wantMode := os.FileMode(0o644)
			wantGroup := -1
			switch change {
			case "lease break":
				// Trigger a pending break without waiting for the guard to close.
				if f, err := root.OpenFile("file", os.O_WRONLY|unix.O_NONBLOCK, 0); err == nil {
					f.Close()
					t.Fatal("opened guarded file for writing")
				} else if !errors.Is(err, unix.EWOULDBLOCK) {
					t.Fatalf("expected a pending write, got %v", err)
				}
			case "chmod":
				wantMode = 0o600
				if err := observer.Chmod(wantMode); err != nil {
					t.Fatal(err)
				}
			case "xattr":
				setTestAttr(t, filepath.Join(dir, "file"))
			case "group":
				var before unix.Stat_t
				if err := unix.Fstat(int(observer.Fd()), &before); err != nil {
					t.Fatal(err)
				}
				groups, err := os.Getgroups()
				if err != nil {
					t.Fatal(err)
				}
				for _, group := range groups {
					if group != int(before.Gid) && observer.Chown(-1, group) == nil {
						wantGroup = group
						break
					}
				}
				if wantGroup < 0 {
					t.Skip("requires membership in a second group")
				}
			}
			if err := checkGuardedOriginal(guard, initial); !errors.Is(err, errChanged) {
				t.Fatalf("missed metadata or lease change: %v", err)
			}
			expect(t, filepath.Join(dir, "file"), "before")
			if info, err := root.Stat("file"); err != nil || info.Mode().Perm() != wantMode {
				t.Fatalf("lost original permissions: %v (%v)", info, err)
			}
		})
	}
}
