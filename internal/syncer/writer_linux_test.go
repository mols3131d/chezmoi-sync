package syncer

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mols3131d/chezmoi-sync/internal/testenv"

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

func TestInstallGuardReadLease(t *testing.T) {
	dir := t.TempDir()
	root := testRoot(t, dir)
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	supported := testenv.SupportsReadLease(t, path)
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

func TestPublishRefusesOpenWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	put(t, path, "before")
	editor := testenv.OpenWriter(t, path)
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
			if !testenv.SupportsReadLease(t, filepath.Join(dir, "file")) {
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
				testenv.SetAttr(t, filepath.Join(dir, "file"))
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
